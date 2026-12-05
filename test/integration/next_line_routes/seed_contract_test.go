//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/EduGoGroup/edugo-shared/common/types/enum"
	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

// TestPermissionKeysExistEverywhere cruza cada clave de la línea con
// iam.permissions (lo sembrado) y con enum.AllPermissions (lo que compilan las
// APIs). El módulo postgres no importa edugo-shared: por eso vive aquí.
func TestPermissionKeysExistEverywhere(t *testing.T) {
	contract := next.BuildContract()
	require.NotEmpty(t, contract.Permissions)

	var seeded []string
	require.NoError(t, roleflow.Get().DB.Raw("SELECT name FROM iam.permissions").Scan(&seeded).Error)

	keys := make([]string, 0, len(contract.Permissions))
	for _, permission := range contract.Permissions {
		keys = append(keys, permission.Name)
		require.Truef(t, enum.AllPermissions[enum.Permission(permission.Name)],
			"%s no está en enum.AllPermissions", permission.Name)
	}
	require.ElementsMatch(t, keys, seeded, "iam.permissions lleva exactamente las claves del contrato")
}

// TestEveryGrantIsUsedByAnAllowedCell afirma que la línea no siembra un grant
// «por si acaso»: cada uno abre al menos una celda permitida de routeTable. El
// comodín de super_admin queda exento (nadie entra con él).
func TestEveryGrantIsUsedByAnAllowedCell(t *testing.T) {
	contract := next.BuildContract()
	roleNames := map[string]string{}
	for _, role := range contract.Roles {
		roleNames[role.ID.String()] = role.Name
	}

	for _, grant := range contract.Grants {
		if grant.Pattern == next.GrantAll {
			continue
		}
		role := roleNames[grant.RoleID.String()]
		used := false
		for _, r := range routeTable {
			if r.Permission == grant.Pattern && r.allows(role) {
				used = true
			}
		}
		require.Truef(t, used, "el grant %s de %s no abre ninguna celda de la tabla", grant.Pattern, role)
	}
}

// TestEveryScreenPointsAtARouteOfTheTable afirma que el api_base_path de cada
// instancia SDUI es una ruta de la tabla, y que su permiso es una clave de ella.
func TestEveryScreenPointsAtARouteOfTheTable(t *testing.T) {
	for _, screen := range next.BuildContract().Screens {
		var slot struct {
			Rendering   string `json:"rendering"`
			APIBasePath string `json:"api_base_path"`
		}
		require.NoError(t, json.Unmarshal(screen.SlotData, &slot), screen.ScreenKey)
		require.Equal(t, next.RenderingSDUI, slot.Rendering, screen.ScreenKey)

		pathInTable, permissionInTable := false, false
		for _, r := range routeTable {
			if r.Path == slot.APIBasePath {
				pathInTable = true
			}
			if screen.RequiredPermission != nil && r.Permission == *screen.RequiredPermission {
				permissionInTable = true
			}
		}
		require.Truef(t, pathInTable, "%s: %q no es una ruta de la tabla", screen.ScreenKey, slot.APIBasePath)
		require.Truef(t, permissionInTable, "%s: su permiso no lo exige ninguna ruta de la tabla", screen.ScreenKey)
	}
}

// TestLandingsAreScreensOfTheLine afirma lo sembrado: cada landing de un rol es
// una instancia de la línea o NULL.
func TestLandingsAreScreensOfTheLine(t *testing.T) {
	var dangling []string
	require.NoError(t, roleflow.Get().DB.Raw(`
		SELECT r.name FROM iam.roles r
		WHERE r.landing_screen_key IS NOT NULL
		  AND NOT EXISTS (SELECT 1 FROM ui_config.screen_instances s WHERE s.screen_key = r.landing_screen_key)
	`).Scan(&dangling).Error)
	require.Empty(t, dangling, "roles con un landing que no es una pantalla de la línea")
}

type menuItem struct {
	Key         string     `json:"key"`
	DisplayName string     `json:"display_name"`
	Icon        string     `json:"icon"`
	Children    []menuItem `json:"children"`
}

// TestMenuPerRole afirma el menú de cada rol: el docente ve Académico ›
// Anuncios, con las claves y los iconos del seed de hoy; la estudiante, nada.
func TestMenuPerRole(t *testing.T) {
	menuOf := func(bearer string) []menuItem {
		status, raw := call(t, platform(t), http.MethodGet, "/api/v1/menu", bearer, nil)
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		var out struct {
			Items []menuItem `json:"items"`
		}
		require.NoError(t, json.Unmarshal(raw, &out))
		return out.Items
	}

	teacher := menuOf(teacherSession(t).AccessToken)
	require.Len(t, teacher, 1)
	require.Equal(t, next.ResourceAcademicKey, teacher[0].Key)
	require.Equal(t, "Académico", teacher[0].DisplayName)
	require.Equal(t, "graduation-cap", teacher[0].Icon)
	require.Len(t, teacher[0].Children, 1)
	require.Equal(t, next.ResourceAnnouncementsKey, teacher[0].Children[0].Key)
	require.Equal(t, "Anuncios", teacher[0].Children[0].DisplayName)
	require.Equal(t, "bullhorn", teacher[0].Children[0].Icon)

	require.Empty(t, menuOf(exchange(t, next.StudentEmail).AccessToken), "la estudiante no tiene menú hasta la HU-02.1")
}

// TestTeacherBundleCarriesBothScreens afirma que el bundle del docente lleva
// las dos pantallas con su slot_data completo y con las acciones de la plantilla
// resueltas a las claves de la línea (ADR 0003: slot.permission).
func TestTeacherBundleCarriesBothScreens(t *testing.T) {
	status, raw := call(t, platform(t), http.MethodGet, "/api/v1/sync/bundle", teacherSession(t).AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)

	var bundle struct {
		Screens map[string]struct {
			SlotData map[string]json.RawMessage `json:"slot_data"`
		} `json:"screens"`
	}
	require.NoError(t, json.Unmarshal(raw, &bundle))

	slotKeys := map[string][]string{
		next.ScreenAnnouncementsListKey: {"rendering", "api_prefix", "api_base_path", "pagination", "items_key", "total_key", "actions"},
		next.ScreenAnnouncementFormKey:  {"rendering", "api_prefix", "api_base_path", "item_path", "always_send", "fields", "actions"},
	}
	// Los valores que el cliente suplía en su contrato local.
	slotValues := map[string]map[string]string{
		next.ScreenAnnouncementsListKey: {
			"pagination": `{"page_param": "page", "size_param": "per_page", "size": 10}`,
			"items_key":  `"data"`,
			"total_key":  `"total"`,
		},
		next.ScreenAnnouncementFormKey: {
			"item_path":   `"/{id}"`,
			"always_send": `[]`,
		},
	}
	require.Len(t, bundle.Screens, len(slotKeys), "el bundle lleva las pantallas de la línea y ninguna más")

	for key, wanted := range slotKeys {
		screen, ok := bundle.Screens[key]
		require.Truef(t, ok, "el bundle no trae %s", key)
		for _, slotKey := range wanted {
			require.Containsf(t, screen.SlotData, slotKey, "%s: falta slot_data.%s", key, slotKey)
		}
		require.JSONEq(t, `"`+next.RenderingSDUI+`"`, string(screen.SlotData["rendering"]))
		require.JSONEq(t, `"`+next.AnnouncementsAPIBasePath+`"`, string(screen.SlotData["api_base_path"]))

		for slotKey, value := range slotValues[key] {
			require.JSONEqf(t, value, string(screen.SlotData[slotKey]), "%s: slot_data.%s", key, slotKey)
		}

		// Cada acción resuelta lleva una clave del contrato, no el marcador.
		actions := string(screen.SlotData["actions"])
		require.NotContains(t, actions, "$resource$", key)
		require.True(t, strings.Contains(actions, "academic.announcements."), "%s: acciones sin permiso: %s", key, actions)
	}
}
