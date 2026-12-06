//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"net/http"
	"regexp"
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

// TestEveryScreenPointsAtARouteOfTheTable afirma que cada ruta que una
// instancia SDUI declara es una ruta de la tabla: su api_base_path, o el
// api_base_path con su item_path cuando lo trae (el detalle no lista), y el
// download_path de sus archivos cuando lo trae. Y que su permiso es una clave
// que exige alguna ruta de la tabla.
func TestEveryScreenPointsAtARouteOfTheTable(t *testing.T) {
	inTable := func(path string) bool {
		for _, r := range routeTable {
			if r.Path == path {
				return true
			}
		}
		return false
	}

	for _, screen := range next.BuildContract().Screens {
		var slot struct {
			Rendering   string `json:"rendering"`
			APIBasePath string `json:"api_base_path"`
			ItemPath    string `json:"item_path"`
			Files       *struct {
				DownloadPath string `json:"download_path"`
			} `json:"files"`
		}
		require.NoError(t, json.Unmarshal(screen.SlotData, &slot), screen.ScreenKey)
		require.Equal(t, next.RenderingSDUI, slot.Rendering, screen.ScreenKey)

		pathInTable := inTable(slot.APIBasePath)
		if slot.ItemPath != "" && inTable(slot.APIBasePath+routePattern(slot.ItemPath)) {
			pathInTable = true
		}
		require.Truef(t, pathInTable, "%s: ni %q ni %q son rutas de la tabla",
			screen.ScreenKey, slot.APIBasePath, slot.APIBasePath+slot.ItemPath)

		if slot.Files != nil {
			download := slot.APIBasePath + routePattern(slot.Files.DownloadPath)
			require.Truef(t, inTable(download), "%s: %q no es una ruta de la tabla", screen.ScreenKey, download)
		}

		permissionInTable := false
		for _, r := range routeTable {
			if screen.RequiredPermission != nil && r.Permission == *screen.RequiredPermission {
				permissionInTable = true
			}
		}
		require.Truef(t, permissionInTable, "%s: su permiso no lo exige ninguna ruta de la tabla", screen.ScreenKey)
	}
}

// routePattern pasa los marcadores del slot_data ({id}) a los de la tabla (:id).
func routePattern(path string) string {
	return placeholder.ReplaceAllString(path, ":$1")
}

var placeholder = regexp.MustCompile(`\{([a-z_]+)\}`)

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
// Anuncios y la estudiante Contenido › Materiales (HU-02.1), con las claves y
// los iconos del seed.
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
	requireOneBranch := func(items []menuItem, root, rootName, rootIcon, leaf, leafName, leafIcon string) {
		t.Helper()
		require.Len(t, items, 1)
		require.Equal(t, root, items[0].Key)
		require.Equal(t, rootName, items[0].DisplayName)
		require.Equal(t, rootIcon, items[0].Icon)
		require.Len(t, items[0].Children, 1)
		require.Equal(t, leaf, items[0].Children[0].Key)
		require.Equal(t, leafName, items[0].Children[0].DisplayName)
		require.Equal(t, leafIcon, items[0].Children[0].Icon)
	}

	requireOneBranch(menuOf(teacherSession(t).AccessToken),
		next.ResourceAcademicKey, "Académico", "graduation-cap",
		next.ResourceAnnouncementsKey, "Anuncios", "bullhorn")
	requireOneBranch(menuOf(exchange(t, next.StudentEmail).AccessToken),
		next.ResourceContentKey, "Contenido", "book-open",
		next.ResourceMaterialsKey, "Materiales", "book")
}

// bundleScreen es lo que la suite lee de una pantalla del bundle.
type bundleScreen struct {
	SlotData map[string]json.RawMessage `json:"slot_data"`
}

// screenExpectation es lo que el bundle debe traer de una pantalla: las claves
// de slot_data, los valores que el cliente suplía en su contrato local, su ruta
// base y el prefijo de las claves de sus acciones resueltas ("" = sin acciones).
type screenExpectation struct {
	slotKeys      []string
	slotValues    map[string]string
	apiBasePath   string
	actionsPrefix string
}

var bundleExpectations = map[string]screenExpectation{
	next.ScreenAnnouncementsListKey: {
		slotKeys: []string{"rendering", "api_prefix", "api_base_path", "pagination", "items_key", "total_key", "actions"},
		slotValues: map[string]string{
			"pagination": `{"page_param": "page", "size_param": "per_page", "size": 10}`,
			"items_key":  `"data"`,
			"total_key":  `"total"`,
		},
		apiBasePath:   next.AnnouncementsAPIBasePath,
		actionsPrefix: "academic.announcements.",
	},
	next.ScreenAnnouncementFormKey: {
		slotKeys: []string{"rendering", "api_prefix", "api_base_path", "item_path", "always_send", "fields", "actions"},
		slotValues: map[string]string{
			"item_path":   `"/{id}"`,
			"always_send": `[]`,
		},
		apiBasePath:   next.AnnouncementsAPIBasePath,
		actionsPrefix: "academic.announcements.",
	},
	next.ScreenMyMaterialsListKey: {
		slotKeys: []string{"rendering", "api_prefix", "api_base_path", "pagination", "items_key", "total_key", "columns"},
		slotValues: map[string]string{
			"api_prefix": `"learning"`,
			"pagination": `"none"`,
			"items_key":  `"materials"`,
			"total_key":  `"total"`,
		},
		apiBasePath: next.MyMaterialsAPIBasePath,
	},
	next.ScreenMaterialDetailKey: {
		slotKeys: []string{"rendering", "api_prefix", "api_base_path", "item_path", "title_key", "sections", "files", "actions"},
		slotValues: map[string]string{
			"api_prefix": `"learning"`,
			"item_path":  `"/{id}"`,
			"title_key":  `"title"`,
		},
		apiBasePath:   next.MaterialsAPIBasePath,
		actionsPrefix: next.PermMaterialsDownload,
	},
}

// TestBundleCarriesTheFourScreens afirma que el bundle del docente y el de la
// estudiante llevan las cuatro pantallas de la línea, y ninguna más, con su
// slot_data completo y con las acciones de la plantilla resueltas a las claves
// de la línea (ADR 0003: slot.permission).
func TestBundleCarriesTheFourScreens(t *testing.T) {
	sessions := map[string]session{
		next.RoleTeacher: teacherSession(t),
		next.RoleStudent: exchange(t, next.StudentEmail),
	}
	for role, s := range sessions {
		t.Run(role, func(t *testing.T) {
			status, raw := call(t, platform(t), http.MethodGet, "/api/v1/sync/bundle", s.AccessToken, nil)
			require.Equalf(t, http.StatusOK, status, "%s", raw)

			var bundle struct {
				Screens map[string]bundleScreen `json:"screens"`
			}
			require.NoError(t, json.Unmarshal(raw, &bundle))
			require.Len(t, bundle.Screens, len(bundleExpectations), "el bundle lleva las pantallas de la línea y ninguna más")

			for key, want := range bundleExpectations {
				screen, ok := bundle.Screens[key]
				require.Truef(t, ok, "el bundle no trae %s", key)
				for _, slotKey := range want.slotKeys {
					require.Containsf(t, screen.SlotData, slotKey, "%s: falta slot_data.%s", key, slotKey)
				}
				require.JSONEq(t, `"`+next.RenderingSDUI+`"`, string(screen.SlotData["rendering"]))
				require.JSONEq(t, `"`+want.apiBasePath+`"`, string(screen.SlotData["api_base_path"]))
				for slotKey, value := range want.slotValues {
					require.JSONEqf(t, value, string(screen.SlotData[slotKey]), "%s: slot_data.%s", key, slotKey)
				}

				// Cada acción resuelta lleva una clave del contrato, no el marcador.
				actions := string(screen.SlotData["actions"])
				require.NotContains(t, actions, "$resource$", key)
				if want.actionsPrefix != "" {
					require.Truef(t, strings.Contains(actions, want.actionsPrefix), "%s: acciones sin permiso: %s", key, actions)
				}
			}
		})
	}
}
