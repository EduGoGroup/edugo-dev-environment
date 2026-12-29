//go:build integration

// Package guardian_ward_grades_flow valida el endpoint nuevo de academic
// GET /me/wards/grades (plan 024 · F3 · S1): el lector ":own" de NOTAS del
// acudido para el representante/guardián en contexto ward.
//
// Por qué un Setup propio (y no roleflow.Setup): el endpoint vive en ACADEMIC,
// pero el token ward del guardián lo emite IDENTITY (login auto-resuelve a su
// acudido). roleflow.Setup solo levanta identity; superadmin_flow demuestra el
// patrón multi-API. Este paquete espeja superadmin_flow: UN testcontainer
// postgres compartido + identity y academic in-process sobre la MISMA gorm.DB y
// el MISMO AUTH_JWT_SECRET, sembrado con migrations + playground_v2 `base`
// (mismo seed que roleflow → trae mendoza↔sofia activo + la nota de Sofia).
//
// El Setup expone también el *sql.DB del container para que T2 (revalidación
// por-request) pueda revocar el vínculo guardian_relations directamente en la BD
// y re-pegar el endpoint con el mismo token.
package guardian_ward_grades_flow_test

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/EduGoGroup/edugo-shared/audit"
	"github.com/EduGoGroup/edugo-shared/logger"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	infraMigrations "github.com/EduGoGroup/edugo-infrastructure/postgres/migrations"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/system"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	academicBuilder "github.com/edugo/edugo-api-academic/cmd/builder"
	academicConfig "github.com/edugo/edugo-api-academic/cmd/config"
)

// Issuer compartido: identity firma el Context Token ES256 con el par de
// roleflow.StartIdentityServer y exporta su pública en AUTH_CONTEXT_PUBLIC_KEYS,
// que academic lee al construirse. Si el issuer o la clave divergen, el
// primer GET con Authorization rompe en 401.
const (
	sharedJWTIssuer = "edugo-test-guardian-ward-grades-flow"

	testDBName     = "test_guardian_ward_grades_flow"
	testDBUser     = "test"
	testDBPassword = "test"
	testDBImage    = "postgres:16-alpine"

	accessTokenDuration  = 15 * time.Minute
	refreshTokenDuration = 7 * 24 * time.Hour
)

// Variables globales compartidas por todos los subtests del paquete.
var (
	testDB    *gorm.DB
	testSQLDB *sql.DB // acceso directo al pool para el UPDATE de revocación (T2).

	identityServer *httptest.Server
	academicServer *httptest.Server
)

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	if os.Getenv("ENABLE_INTEGRATION_TESTS") != "true" {
		fmt.Fprintln(os.Stderr, "guardian_ward_grades_flow: ENABLE_INTEGRATION_TESTS!=true — skipping")
		return 0
	}

	ctx := context.Background()

	// 1. Postgres efímero.
	container, gdb, sqlDB, err := startPostgres(ctx)
	if err != nil {
		log.Printf("guardian_ward_grades_flow: postgres: %v", err)
		return 1
	}
	defer func() {
		_ = sqlDB.Close()
		_ = container.Terminate(ctx)
	}()
	testDB = gdb
	testSQLDB = sqlDB

	// 2. migrations.Migrate(Force=true, PlaygroundV2="base") — DDL L0..L4 + el
	//    mundo `base`: 2 escuelas, usuarios @edugo.test, el vínculo
	//    academic.guardian_relations mendoza(…0011)↔sofia(…0009) ACTIVO y la nota
	//    de Sofia (Matematicas 5A, membership bb…03). Mismo seed que roleflow.
	if _, err := infraMigrations.Migrate(sqlDB, infraMigrations.MigrateOptions{
		Force:        true,
		PlaygroundV2: "base",
		DBUser:       testDBUser,
	}); err != nil {
		log.Printf("guardian_ward_grades_flow: migrate: %v", err)
		return 1
	}

	// 2.1 base.Apply usa upsert idempotente y NO trunca tablas, así que las filas
	//     L0 de system sobreviven. Re-aplicar system (idempotente vía OnConflict
	//     DoNothing por id) blinda el catálogo, igual que roleflow/superadmin_flow.
	if err := system.ApplySystem(sqlDB, ""); err != nil {
		log.Printf("guardian_ward_grades_flow: re-apply system: %v", err)
		return 1
	}

	// 3. Levantar identity + academic sobre la MISMA gorm.DB y el MISMO JWT.
	identityServer = startIdentityServer(testDB)
	defer identityServer.Close()

	academicServer = startAcademicServer(testDB)
	defer academicServer.Close()

	return m.Run()
}

func startPostgres(ctx context.Context) (*tcpostgres.PostgresContainer, *gorm.DB, *sql.DB, error) {
	container, err := tcpostgres.Run(ctx,
		testDBImage,
		tcpostgres.WithDatabase(testDBName),
		tcpostgres.WithUsername(testDBUser),
		tcpostgres.WithPassword(testDBPassword),
		testcontainers.WithTmpfs(map[string]string{"/var/lib/postgresql/data": "rw,size=1g"}),
		testcontainers.WithCmdArgs("-c", "max_wal_size=128MB"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(60*time.Second),
		),
	)
	if err != nil {
		// Run can return a created container together with the error: remove it here, not via Ryuk.
		_ = testcontainers.TerminateContainer(container)
		return nil, nil, nil, fmt.Errorf("start postgres container: %w", err)
	}
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		_ = container.Terminate(ctx)
		return nil, nil, nil, fmt.Errorf("get DSN: %w", err)
	}
	gdb, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		_ = container.Terminate(ctx)
		return nil, nil, nil, fmt.Errorf("gorm open: %w", err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		_ = container.Terminate(ctx)
		return nil, nil, nil, fmt.Errorf("gorm.DB(): %w", err)
	}
	return container, gdb, sqlDB, nil
}

// startIdentityServer delega en roleflow.StartIdentityServer: identity con el
// exchange contra un identity-core falso (plan 053 T3.3, sin login propio).
// Exporta AUTH_CONTEXT_PUBLIC_KEYS, así que va ANTES de los demás servers.
func startIdentityServer(db *gorm.DB) *httptest.Server {
	server, err := roleflow.StartIdentityServer(db, sharedJWTIssuer)
	if err != nil {
		panic(fmt.Sprintf("identity server: %v", err))
	}
	return server
}

func startAcademicServer(db *gorm.DB) *httptest.Server {
	cfg := &academicConfig.Config{
		Environment: "development",
		Server: academicConfig.ServerConfig{
			Port: 0,
			Host: "127.0.0.1",
		},
		Auth: academicConfig.AuthConfig{
			JWT: academicConfig.JWTConfig{
				Issuer:               sharedJWTIssuer,
				AccessTokenDuration:  accessTokenDuration,
				RefreshTokenDuration: refreshTokenDuration,
			},
		},
		Logging: academicConfig.LoggingConfig{Level: "error", Format: "text"},
		CORS: academicConfig.CORSConfig{
			AllowedOrigins: "*",
			AllowedMethods: "GET,POST,PUT,PATCH,DELETE,OPTIONS",
			AllowedHeaders: "Content-Type,Authorization,X-Request-ID",
		},
	}

	log := newNoOpLogger()
	auditLog := audit.NewNoopAuditLogger()
	c, err := academicBuilder.NewContainer(db, log, cfg, auditLog)
	if err != nil {
		panic(fmt.Sprintf("academic container: %v", err))
	}
	return httptest.NewServer(c.SetupRouter(cfg, log, "dev", "dev"))
}

// noOpLogger silencia los logs de los AppServer en tests.
type noOpLogger struct{}

func newNoOpLogger() logger.Logger                { return &noOpLogger{} }
func (l *noOpLogger) Debug(_ string, _ ...any)    {}
func (l *noOpLogger) Info(_ string, _ ...any)     {}
func (l *noOpLogger) Warn(_ string, _ ...any)     {}
func (l *noOpLogger) Error(_ string, _ ...any)    {}
func (l *noOpLogger) Fatal(_ string, _ ...any)    {}
func (l *noOpLogger) With(_ ...any) logger.Logger { return l }
func (l *noOpLogger) Sync() error                 { return nil }
