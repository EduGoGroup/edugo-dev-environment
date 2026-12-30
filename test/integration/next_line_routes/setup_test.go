//go:build integration

// Package next_line_routes_test recorre la tabla «Rutas y permisos» de la ficha
// AR-02.2 contra la línea nueva de seed (`next`): una base migrada con
// MigrateOptions.SeedLine = "next", sin system ni playground_v2, con identity,
// platform, learning y academic reales en el mismo proceso.
//
// Los anuncios los sirve platform (no academic), los materiales y evaluaciones
// (HU-02.1 a HU-02.6) learning, y las rutas de acudido (AR-03.1) academic, así
// que la suite levanta esas cuatro APIs. Cuando una HU traiga la primera ruta
// de otra API, añade aquí su servidor y su fila en routeTable.
package next_line_routes_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/EduGoGroup/edugo-shared/audit"
	"github.com/EduGoGroup/edugo-shared/logger"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
	learningBuilder "github.com/edugo/edugo-api-learning/cmd/builder"
	learningConfig "github.com/edugo/edugo-api-learning/cmd/config"
	platformBuilder "github.com/edugo/edugo-api-platform/cmd/builder"
	platformConfig "github.com/edugo/edugo-api-platform/cmd/config"
)

const (
	seedLine = "next"

	// El issuer con el que roleflow firma el Context Token: platform valida
	// contra el mismo, con la pública que exporta StartIdentityServer.
	jwtIssuer = "edugo-test-roleflow"

	codeInsufficientPermissions = "INSUFFICIENT_PERMISSIONS"

	// El almacenamiento de learning en la suite: un cliente S3 que solo firma.
	// Firmar una URL (SigV4 en la consulta) no sale a la red, así que download-url
	// responde 200 con la clave sembrada sin MinIO; nadie descarga el objeto. El
	// host es .invalid (RFC 2606) para que una petición real fallara en el acto.
	storageEndpoint = "http://storage.invalid"
	storageBucket   = "edugo-materials"
	storageRegion   = "us-east-1"
	storageDummyKey = "test" // edugo:not-a-secret
)

func TestMain(m *testing.M) {
	os.Exit(roleflow.SetupLine(m, seedLine))
}

var (
	platformOnce   sync.Once
	platformServer *httptest.Server
)

// platform devuelve el servidor de platform sobre la base de la línea. Se
// construye en el primer uso: para entonces identity ya exportó
// AUTH_CONTEXT_PUBLIC_KEYS, que platform lee al construirse.
func platform(t *testing.T) *httptest.Server {
	t.Helper()
	platformOnce.Do(func() {
		cfg := &platformConfig.Config{
			Environment: "development",
			Server:      platformConfig.ServerConfig{Port: 0, Host: "127.0.0.1"},
			Auth: platformConfig.AuthConfig{
				JWT: platformConfig.JWTConfig{
					Issuer:               jwtIssuer,
					AccessTokenDuration:  15 * time.Minute,
					RefreshTokenDuration: 7 * 24 * time.Hour,
				},
			},
			Logging: platformConfig.LoggingConfig{Level: "error", Format: "json"},
			CORS: platformConfig.CORSConfig{
				AllowedOrigins: "*",
				AllowedMethods: "GET,POST,PUT,DELETE,OPTIONS",
				AllowedHeaders: "Origin,Content-Type,Accept,Authorization",
			},
		}
		log := &noOpLogger{}
		c, err := platformBuilder.NewContainer(roleflow.Get().DB, log, cfg, audit.NewNoopAuditLogger())
		require.NoError(t, err, "platform container")
		platformServer = httptest.NewServer(c.SetupRouter(cfg, log, "dev", "dev"))
	})
	require.NotNil(t, platformServer, "platform no arrancó")
	return platformServer
}

var (
	learningOnce   sync.Once
	learningServer *httptest.Server
)

// learning devuelve el servidor de learning sobre la base de la línea, con el
// almacenamiento que solo firma (storageEndpoint). Como platform, se construye
// en el primer uso, cuando identity ya exportó AUTH_CONTEXT_PUBLIC_KEYS. Sin
// Rabbit: learning degrada sus publicadores a nil.
func learning(t *testing.T) *httptest.Server {
	t.Helper()
	learningOnce.Do(func() {
		cfg := &learningConfig.Config{
			Environment: "development",
			Server:      learningConfig.ServerConfig{Port: 0, Host: "127.0.0.1"},
			Auth:        learningConfig.AuthConfig{JWT: learningConfig.JWTConfig{Issuer: jwtIssuer}},
			// La nota de la escuela que no tiene la suya. No es la de ninguna sembrada.
			Assessment: learningConfig.AssessmentConfig{DefaultPassThreshold: 55},
			Storage: learningConfig.StorageConfig{S3: learningConfig.S3Config{
				Region: storageRegion, Bucket: storageBucket, Endpoint: storageEndpoint,
				ForcePathStyle: true, PresignExpiry: 15 * time.Minute,
			}},
			Logging: learningConfig.LoggingConfig{Level: "error", Format: "json"},
			CORS: learningConfig.CORSConfig{
				AllowedOrigins: "*",
				AllowedMethods: "GET,POST,PUT,DELETE,OPTIONS",
				AllowedHeaders: "Origin,Content-Type,Accept,Authorization",
			},
		}
		s3Client := s3.New(s3.Options{
			Region:       storageRegion,
			BaseEndpoint: aws.String(storageEndpoint),
			UsePathStyle: true,
			Credentials:  credentials.NewStaticCredentialsProvider(storageDummyKey, storageDummyKey, ""),
		})
		log := &noOpLogger{}
		c, err := learningBuilder.NewContainer(roleflow.Get().DB, s3Client, nil, log, cfg)
		require.NoError(t, err, "learning container")
		learningServer = httptest.NewServer(c.SetupRouter(cfg, log, "dev", "dev"))
	})
	require.NotNil(t, learningServer, "learning no arrancó")
	return learningServer
}

// activeContext es el contexto activo de una sesión.
type activeContext struct {
	RoleName         string          `json:"role_name"`
	SchoolID         string          `json:"school_id"`
	AcademicUnitID   string          `json:"academic_unit_id"`
	AcademicUnitName string          `json:"academic_unit_name"`
	Landing          string          `json:"landing"`
	Grants           roleflow.Grants `json:"grants"`
	SubjectStudentID string          `json:"subject_student_id"`
	ActorMode        string          `json:"actor_mode"`
}

// session es lo que la suite usa de un canje o de un cambio de contexto. El
// canje lo devuelve en `active_context` y switch-context en `context`:
// parseSession deja los dos en ActiveContext.
type session struct {
	AccessToken string `json:"access_token"`
	Schools     []struct {
		ID string `json:"id"`
	} `json:"schools"`
	Wards         []roleflow.Ward `json:"wards"`
	ActiveContext *activeContext  `json:"active_context"`
	Context       *activeContext  `json:"context"`
}

func parseSession(t *testing.T, raw []byte) session {
	t.Helper()
	var s session
	require.NoError(t, json.Unmarshal(raw, &s), "body=%s", raw)
	require.NotEmpty(t, s.AccessToken, "access_token vacío: %s", raw)
	if s.ActiveContext == nil {
		s.ActiveContext = s.Context
	}
	return s
}

// exchange canjea el Identity Token de email y exige 200.
func exchange(t *testing.T, email string) session {
	t.Helper()
	status, raw := roleflow.Exchange(t, roleflow.Get().Server, email, nil)
	require.Equalf(t, http.StatusOK, status, "canje de %s: %s", email, raw)
	return parseSession(t, raw)
}

// teacherSession canjea al docente (dos escuelas: el canje no elige contexto) y
// lo deja en 5to A de San Ignacio.
func teacherSession(t *testing.T) session {
	t.Helper()
	s := exchange(t, next.TeacherEmail)
	status, raw := roleflow.SwitchSubject(t, roleflow.Get().Server, s.AccessToken, "",
		next.SchoolSanIgnacioID, next.UnitFifthAID)
	require.Equalf(t, http.StatusOK, status, "switch-context del docente: %s", raw)
	s = parseSession(t, raw)
	require.NotNil(t, s.ActiveContext, "switch-context sin contexto: %s", raw)
	return s
}

// call hace una petición con bearer y, si body no es nil, JSON. Devuelve el
// status y el cuerpo crudo.
func call(t *testing.T, server *httptest.Server, method, path, bearer string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, server.URL+path, reader)
	require.NoError(t, err)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, raw
}

// requireDenied afirma la denegación por permiso: 403 con su código.
func requireDenied(t *testing.T, label string, status int, raw []byte) {
	t.Helper()
	require.Equalf(t, http.StatusForbidden, status, "%s: %s", label, raw)
	var out struct {
		Code string `json:"code"`
	}
	require.NoError(t, json.Unmarshal(raw, &out), "%s: %s", label, raw)
	require.Equalf(t, codeInsufficientPermissions, out.Code, "%s: %s", label, raw)
}

type noOpLogger struct{}

func (l *noOpLogger) Debug(_ string, _ ...any)    {}
func (l *noOpLogger) Info(_ string, _ ...any)     {}
func (l *noOpLogger) Warn(_ string, _ ...any)     {}
func (l *noOpLogger) Error(_ string, _ ...any)    {}
func (l *noOpLogger) Fatal(_ string, _ ...any)    {}
func (l *noOpLogger) With(_ ...any) logger.Logger { return l }
func (l *noOpLogger) Sync() error                 { return nil }
