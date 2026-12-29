//go:build integration

// Package roleflow provee setup compartido para los integration tests
// per-rol del paquete `test/integration/<role>_flow/`.
//
// Patrón (Pass 2 — single-path Grants):
//
//  1. Levanta UN postgres efímero por process (TestMain).
//  2. Aplica migrations + playground_v2 `base` (los usuarios canónicos
//     @edugo.test quedan persistidos con sus user_roles ya mirroreados a
//     iam.role_grants). `base` reemplaza al difunto seed `demo` (MP-09 F2):
//     conserva los mismos UUIDs/emails de los roles con flow-test, podando
//     los datos muertos (3ª escuela, edge users, guardians → 024·F1).
//  3. Levanta UN solo identity server contra esa BD (StartIdentityServer, con
//     el exchange contra un identity-core falso); el server siempre devuelve
//     `Grants{Allow, Deny}`.
//
// Las suites per-rol llaman `Setup(m)` desde su `TestMain` y luego usan
// `Login(t, env.Server, email)` que retorna `LoginResponse`
// con `ActiveContext.Grants.Allow/Deny` (patrones path-based literales).
//
// La aserción central es `AssertGrantsContains` — verifica que el set
// de patterns esperado del seed L4 está literalmente presente en
// `Grants.Allow` (sin matching glob: queremos paridad exacta con la
// matriz `roles_permissions.go`).
package roleflow

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/EduGoGroup/edugo-shared/auth"
	"github.com/EduGoGroup/edugo-shared/logger"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	infraMigrations "github.com/EduGoGroup/edugo-infrastructure/postgres/migrations"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/system"
)

const (
	sharedJWTIssuer = "edugo-test-roleflow"

	testDBName     = "test_roleflow"
	testDBUser     = "test"
	testDBPassword = "test"
	testDBImage    = "postgres:16-alpine"

	accessTokenDuration = 15 * time.Minute
)

// Env mantiene el handle al identity server más el container postgres.
// Es global por process porque levantar testcontainers por suite tendría
// costo prohibitivo; el seed base es read-only para los tests.
type Env struct {
	container *tcpostgres.PostgresContainer
	sqlDB     *sql.DB
	DB        *gorm.DB

	Server *httptest.Server
}

var defaultEnv *Env

// Setup arranca el entorno compartido. Llamar desde TestMain de cada
// paquete <role>_flow_test. Si ENABLE_INTEGRATION_TESTS != "true" sale
// con código 0 (skip). En éxito asigna defaultEnv y retorna m.Run().
func Setup(m *testing.M) int { return SetupLine(m, "") }

// SetupLine es Setup con la línea de seed elegida. Vacío = la de hoy (system y
// playground_v2 `base`). Con una línea (`next`, AR-02.2) migra con
// MigrateOptions.SeedLine y NO re-aplica system: la línea trae su contrato y su
// mundo, y una base lleva una línea o la otra.
func SetupLine(m *testing.M, line string) int {
	if os.Getenv("ENABLE_INTEGRATION_TESTS") != "true" {
		fmt.Fprintln(os.Stderr, "roleflow: ENABLE_INTEGRATION_TESTS!=true — skipping")
		return 0
	}

	ctx := context.Background()
	env, err := bootstrap(ctx, line)
	if err != nil {
		log.Fatalf("roleflow: bootstrap: %v", err)
	}
	defer env.teardown(ctx)

	defaultEnv = env
	return m.Run()
}

// Get devuelve el env activo. Falla si no se llamó Setup primero.
func Get() *Env {
	if defaultEnv == nil {
		panic("roleflow: defaultEnv not initialised — Setup(m) must be called from TestMain")
	}
	return defaultEnv
}

func bootstrap(ctx context.Context, line string) (*Env, error) {
	container, gdb, sqlDB, err := startPostgres(ctx)
	if err != nil {
		return nil, fmt.Errorf("postgres: %w", err)
	}
	env := &Env{container: container, sqlDB: sqlDB, DB: gdb}

	if line != "" {
		if err := migrateLine(sqlDB, line); err != nil {
			env.teardown(ctx)
			return nil, err
		}
		return env.startIdentity(ctx)
	}

	// migrations.Migrate(Force=true, PlaygroundV2="base") — incluye L0..L4 +
	// los usuarios canónicos @edugo.test del seed `playground_v2/base` con
	// sus user_roles asignados, mirroreados 1:1 a iam.role_grants.
	if _, err := infraMigrations.Migrate(sqlDB, infraMigrations.MigrateOptions{
		Force:        true,
		PlaygroundV2: "base",
		DBUser:       testDBUser,
	}); err != nil {
		env.teardown(ctx)
		return nil, fmt.Errorf("migrate: %w", err)
	}

	// base.Apply sembra sobre el catálogo de system con upsert idempotente y
	// NO trunca tablas, así que las filas L0 sobreviven. Re-aplicar system
	// (idempotente vía OnConflict DoNothing) blinda el catálogo por si acaso.
	if err := system.ApplySystem(sqlDB, ""); err != nil {
		env.teardown(ctx)
		return nil, fmt.Errorf("re-apply system: %w", err)
	}
	return env.startIdentity(ctx)
}

// migrateLine recrea la base con la línea de seed dada, sin system ni
// playground_v2.
func migrateLine(sqlDB *sql.DB, line string) error {
	if _, err := infraMigrations.Migrate(sqlDB, infraMigrations.MigrateOptions{
		Force:    true,
		SeedLine: line,
		DBUser:   testDBUser,
	}); err != nil {
		return fmt.Errorf("migrate seed line %q: %w", line, err)
	}
	return nil
}

// startIdentity levanta el identity server sobre la base ya sembrada.
func (e *Env) startIdentity(ctx context.Context) (*Env, error) {
	server, err := StartIdentityServer(e.DB, sharedJWTIssuer)
	if err != nil {
		e.teardown(ctx)
		return nil, fmt.Errorf("identity server: %w", err)
	}
	e.Server = server
	return e, nil
}

func (e *Env) teardown(ctx context.Context) {
	if e.Server != nil {
		e.Server.Close()
	}
	if e.sqlDB != nil {
		_ = e.sqlDB.Close()
	}
	if e.container != nil {
		_ = e.container.Terminate(ctx)
	}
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

// Grants es el sub-set tipado de `active_context.grants` del payload
// `POST /auth/exchange`. Match 1:1 con `dto.GrantsDTO` y con `auth.Grants`.
// ActorModeWard marca un contexto activo en el que el usuario autenticado
// (representante) está viendo a un acudido (ADR 0026 DEC-R-A.1). "self" se omite.
const ActorModeWard = "ward"

type Grants struct {
	Allow []string `json:"allow"`
	Deny  []string `json:"deny"`
}

// School es una escuela del usuario (top-level `schools[]` del login) o una
// escuela donde el vínculo guardián↔acudido está activo (`wards[].schools[]`).
type School struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Ward es un acudido del usuario (representante) y las escuelas donde el
// vínculo está activo (ADR 0026). El frontend lo usa para el selector de
// sujeto (self/ward) en switch-context; los tests lo usan para fijar el
// `subject`/`school_id` del switch.
type Ward struct {
	StudentID   string   `json:"student_id"`
	StudentName string   `json:"student_name"`
	Schools     []School `json:"schools"`
}

// LoginResponse es un sub-set tipado del payload `POST /auth/exchange`
// que cubre los campos usados por los tests per-rol.
type LoginResponse struct {
	AccessToken string `json:"access_token"`
	Schools     []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"schools"`
	// Wards son los acudidos del usuario cuando actúa como representante
	// (ADR 0026). Lista vacía para usuarios sin hijos.
	Wards         []Ward `json:"wards"`
	ActiveContext *struct {
		RoleID             string `json:"role_id"`
		RoleName           string `json:"role_name"`
		SchoolID           string `json:"school_id"`
		SchoolName         string `json:"school_name"`
		SubjectStudentID   string `json:"subject_student_id"`
		SubjectStudentName string `json:"subject_student_name"`
		ActorMode          string `json:"actor_mode"`
		Grants             Grants `json:"grants"`
	} `json:"active_context"`
}

// Login abre la sesión de email contra `server` por POST /api/v1/auth/exchange
// (plan 053 T3.3: el login propio ya no existe) y, si el exchange no
// auto-selecciona contexto, lo resuelve con switch-context. Falla el test si el
// status no es 200 o el body no parsea.
func Login(t *testing.T, server *httptest.Server, email string) LoginResponse {
	t.Helper()
	out := LoginRaw(t, server, email)
	// MP-08 DEC-A: con >1 escuela el login NO auto-selecciona contexto
	// (ActiveContext queda nil; el frontend pinta el selector). El seed base
	// hace multi-escuela a prof.martinez y est.carlos (S1+S3), así que para
	// esos roles el contexto se resuelve con un switch-context explícito a la
	// primera escuela disponible. No debilita la aserción: el contexto
	// resuelto trae los grants reales del rol en esa escuela.
	//
	// ADR 0028: un global puro (super_admin sin membership) recibe schools[]
	// vacío; el cliente explora las escuelas con context.browse_schools contra
	// academic /schools. Este env sólo levanta identity, así que la escuela se
	// toma del seed (la primera activa por nombre). El recorrido real de browse
	// lo cubre superadmin_flow.
	if out.ActiveContext == nil {
		schoolID := ""
		if len(out.Schools) > 0 {
			schoolID = out.Schools[0].ID
		} else {
			schoolID = firstSeedSchoolID(t, benchFor(t, server).db)
		}
		out = switchContext(t, server, out, schoolID)
	}
	require.NotNil(t, out.ActiveContext, "login: active_context nil tras switch-context")
	return out
}

// firstSeedSchoolID devuelve el id de la primera escuela activa del seed,
// ordenada por nombre. Sustituye al browse de escuelas para un global puro.
func firstSeedSchoolID(t *testing.T, db *gorm.DB) string {
	t.Helper()
	var id string
	err := db.Raw(
		"SELECT id::text FROM academic.schools WHERE is_active = true AND deleted_at IS NULL ORDER BY name LIMIT 1",
	).Scan(&id).Error
	require.NoError(t, err, "roleflow: reading first seed school")
	require.NotEmpty(t, id, "roleflow: the seed has no active school")
	return id
}

// LoginRaw abre la sesión de email por POST /api/v1/auth/exchange y devuelve la
// respuesta TAL CUAL la emite el server, SIN el bloque de auto-resolución de
// contexto que aplica `Login` (no hace switch-context). Es la sesión que
// necesitan los tests del representante: un usuario solo-guardián (own/Schools
// vacío + ≥2 sujetos) llega con `active_context = nil`. Expone el token +
// schools + wards + active_context (puede ser nil) para que el test decida el
// `subject`/`school_id` del switch.
//
// El exchange tiene el mismo shape de sesión que el login retirado salvo
// refresh_token, que ya no existe (la renovación es un re-exchange).
func LoginRaw(t *testing.T, server *httptest.Server, email string) LoginResponse {
	t.Helper()
	status, raw := Exchange(t, server, email, nil)
	require.Equalf(t, http.StatusOK, status,
		"exchange %s: expected 200, got %d body=%s", email, status, string(raw))

	var out LoginResponse
	require.NoError(t, json.Unmarshal(raw, &out), "exchange: parse body=%s", string(raw))
	require.NotEmpty(t, out.AccessToken, "exchange: access_token empty")
	return out
}

// SwitchSubject ejecuta POST /api/v1/auth/switch-context con el body
// `{subject, school_id?, academic_unit_id?}` (ADR 0026): `subject` selecciona
// el sujeto a activar (`"self"` o `"ward:<student_id>"`), y `school_id`/
// `academic_unit_id` se OMITEN si vienen vacíos (un ward 1-escuela auto-resuelve;
// 2-escuelas exige school_id). Devuelve (status, body) crudos para que el test
// pueda assertar 200 / 403 / 409 y parsear el contrato de cada caso.
func SwitchSubject(t *testing.T, server *httptest.Server, bearer, subject, schoolID, unitID string) (int, []byte) {
	t.Helper()
	payload := map[string]string{}
	if subject != "" {
		payload["subject"] = subject
	}
	if schoolID != "" {
		payload["school_id"] = schoolID
	}
	if unitID != "" {
		payload["academic_unit_id"] = unitID
	}
	body, err := json.Marshal(payload)
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPost,
		server.URL+"/api/v1/auth/switch-context",
		bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+bearer)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, raw
}

// switchContext ejecuta POST /api/v1/auth/switch-context hacia schoolID y
// devuelve una LoginResponse con el AccessToken y ActiveContext resueltos. Se
// usa para usuarios multi-escuela, donde el login no auto-selecciona contexto.
// Si la escuela tiene >1 unidad (DEC-A 409 CONTEXT_UNIT_REQUIRED), resuelve la
// unidad listando las unidades de la escuela y reintenta con la primera; los
// grants son por-rol e idénticos en cualquier unidad de la escuela.
func switchContext(t *testing.T, server *httptest.Server, login LoginResponse, schoolID string) LoginResponse {
	t.Helper()
	status, raw := doSwitchContext(t, server, login.AccessToken, schoolID, "")
	if status == http.StatusConflict {
		unitID := firstSchoolUnitID(t, server, login.AccessToken, schoolID)
		status, raw = doSwitchContext(t, server, login.AccessToken, schoolID, unitID)
	}
	require.Equalf(t, http.StatusOK, status,
		"switch-context school=%s: expected 200, got %d body=%s", schoolID, status, string(raw))

	var sc struct {
		AccessToken string `json:"access_token"`
		Context     *struct {
			RoleID     string `json:"role_id"`
			RoleName   string `json:"role_name"`
			SchoolID   string `json:"school_id"`
			SchoolName string `json:"school_name"`
			Grants     Grants `json:"grants"`
		} `json:"context"`
	}
	require.NoError(t, json.Unmarshal(raw, &sc), "switch-context: parse body=%s", string(raw))
	require.NotNil(t, sc.Context, "switch-context: context nil body=%s", string(raw))

	login.AccessToken = sc.AccessToken
	login.ActiveContext = &struct {
		RoleID             string `json:"role_id"`
		RoleName           string `json:"role_name"`
		SchoolID           string `json:"school_id"`
		SchoolName         string `json:"school_name"`
		SubjectStudentID   string `json:"subject_student_id"`
		SubjectStudentName string `json:"subject_student_name"`
		ActorMode          string `json:"actor_mode"`
		Grants             Grants `json:"grants"`
	}{
		RoleID:     sc.Context.RoleID,
		RoleName:   sc.Context.RoleName,
		SchoolID:   sc.Context.SchoolID,
		SchoolName: sc.Context.SchoolName,
		Grants:     sc.Context.Grants,
	}
	return login
}

// doSwitchContext hace el POST /auth/switch-context con (schoolID, unitID) y
// retorna (status, body). Un unitID vacío deja que el server resuelva la unidad
// si la escuela tiene exactamente una; con varias devuelve 409.
func doSwitchContext(t *testing.T, server *httptest.Server, bearer, schoolID, unitID string) (int, []byte) {
	t.Helper()
	payload := map[string]string{"school_id": schoolID}
	if unitID != "" {
		payload["academic_unit_id"] = unitID
	}
	body, err := json.Marshal(payload)
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPost,
		server.URL+"/api/v1/auth/switch-context",
		bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+bearer)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, raw
}

// firstSchoolUnitID lista las unidades de la escuela vía
// GET /auth/contexts/schools/:id/units y retorna el id de la primera. Falla el
// test si la escuela no tiene unidades.
func firstSchoolUnitID(t *testing.T, server *httptest.Server, bearer, schoolID string) string {
	t.Helper()
	status, raw := GetJSON(t, server,
		"/api/v1/auth/contexts/schools/"+schoolID+"/units", bearer)
	require.Equalf(t, http.StatusOK, status,
		"list units school=%s: expected 200, got %d body=%s", schoolID, status, string(raw))

	var out struct {
		Units []struct {
			ID string `json:"id"`
		} `json:"units"`
	}
	require.NoError(t, json.Unmarshal(raw, &out), "list units: parse body=%s", string(raw))
	require.NotEmptyf(t, out.Units, "list units school=%s: ninguna unidad", schoolID)
	return out.Units[0].ID
}

// GetJSON ejecuta GET con bearer y retorna (status, body bytes).
func GetJSON(t *testing.T, server *httptest.Server, path, bearer string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, server.URL+path, nil)
	require.NoError(t, err)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, body
}

// AssertGrantsContains valida que cada permiso esperado está cubierto
// por algún pattern en `grants.Allow` y NO está negado por `grants.Deny`,
// usando el mismo matcher que el runtime (`auth.PermissionMatches`).
// Pass 3 wildcard-first: el seed emite patterns como `academic.*`, así
// que la aserción ya no compara literales — pregunta semántica "este
// rol puede X" y deja al matcher decidir.
func AssertGrantsContains(t *testing.T, grants Grants, expectedAllow ...string) {
	t.Helper()
	missing := make([]string, 0)
	for _, want := range expectedAllow {
		if !GrantsAllow(grants, want) {
			missing = append(missing, want)
		}
	}
	require.Emptyf(t, missing,
		"grants no cubre permisos esperados: %v\n  got allow=%v deny=%v",
		missing, grants.Allow, grants.Deny)
}

// GrantsAllow aplica la semántica deny>allow del matcher: un permiso
// queda permitido si algún pattern de Allow lo matchea y ninguno de
// Deny lo cubre.
func GrantsAllow(grants Grants, request string) bool {
	for _, d := range grants.Deny {
		if auth.PermissionMatches(d, request) {
			return false
		}
	}
	for _, a := range grants.Allow {
		if auth.PermissionMatches(a, request) {
			return true
		}
	}
	return false
}

// noOpLogger silencia los logs de las APIs en tests.
type noOpLogger struct{}

func newNoOpLogger() logger.Logger                { return &noOpLogger{} }
func (l *noOpLogger) Debug(_ string, _ ...any)    {}
func (l *noOpLogger) Info(_ string, _ ...any)     {}
func (l *noOpLogger) Warn(_ string, _ ...any)     {}
func (l *noOpLogger) Error(_ string, _ ...any)    {}
func (l *noOpLogger) Fatal(_ string, _ ...any)    {}
func (l *noOpLogger) With(_ ...any) logger.Logger { return l }
func (l *noOpLogger) Sync() error                 { return nil }
