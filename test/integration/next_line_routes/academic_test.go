//go:build integration

package next_line_routes_test

import (
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/EduGoGroup/edugo-shared/audit"
	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	academicBuilder "github.com/edugo/edugo-api-academic/cmd/builder"
	academicConfig "github.com/edugo/edugo-api-academic/cmd/config"
)

var (
	academicOnce   sync.Once
	academicServer *httptest.Server
)

// academic devuelve el servidor de academic sobre la base de la línea. Como
// platform y learning, se construye en el primer uso: para entonces identity ya
// exportó AUTH_CONTEXT_PUBLIC_KEYS.
func academic(t *testing.T) *httptest.Server {
	t.Helper()
	academicOnce.Do(func() {
		cfg := &academicConfig.Config{
			Environment: "development",
			Server:      academicConfig.ServerConfig{Port: 0, Host: "127.0.0.1"},
			Auth: academicConfig.AuthConfig{
				JWT: academicConfig.JWTConfig{
					Issuer:               jwtIssuer,
					AccessTokenDuration:  15 * time.Minute,
					RefreshTokenDuration: 7 * 24 * time.Hour,
				},
			},
			Logging: academicConfig.LoggingConfig{Level: "error", Format: "text"},
			CORS: academicConfig.CORSConfig{
				AllowedOrigins: "*",
				AllowedMethods: "GET,POST,PUT,PATCH,DELETE,OPTIONS",
				AllowedHeaders: "Content-Type,Authorization,X-Request-ID",
			},
		}
		log := &noOpLogger{}
		c, err := academicBuilder.NewContainer(roleflow.Get().DB, log, cfg, audit.NewNoopAuditLogger())
		require.NoError(t, err, "academic container")
		academicServer = httptest.NewServer(c.SetupRouter(cfg, log, "dev", "dev"))
	})
	require.NotNil(t, academicServer, "academic no arrancó")
	return academicServer
}
