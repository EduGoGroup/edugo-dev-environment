//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/EduGoGroup/edugo-shared/common/types/enum"
	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

// apiLocalPermissions son las claves que una API declara como constante
// propia y no están en enum.AllPermissions: `.attempt` vive en learning
// (cmd/builder/routes_attempt.go, permissionAssessmentsStudentAttempt) y los
// sellos de aprobar los arma academic (usecase school_join_request/approve.go,
// approvalPermPrefix). Cada una lleva su API; darla de alta en el enum de edugo-shared la saca de aquí.
var apiLocalPermissions = map[string]string{
	next.PermAssessmentsStudentAttempt: apiLearning,
	next.PermMyWardsMaterialsDownload:  apiLearning,
	next.PermApproveSchoolTeacher:      apiAcademic,
	next.PermApproveSchoolStudent:      apiAcademic,
	next.PermApproveUnitTeacher:        apiAcademic,
	next.PermApproveUnitStudent:        apiAcademic,
}

// TestPermissionKeysExistEverywhere cruza cada clave de la línea con
// iam.permissions (lo sembrado) y con enum.AllPermissions (lo que compilan las
// APIs), salvo las locales de una API (apiLocalPermissions), que la tabla
// de rutas prueba contra esa API. El módulo postgres no importa edugo-shared:
// por eso vive aquí.
func TestPermissionKeysExistEverywhere(t *testing.T) {
	contract := next.BuildContract()
	require.NotEmpty(t, contract.Permissions)

	var seeded []string
	require.NoError(t, roleflow.Get().DB.Raw("SELECT name FROM iam.permissions").Scan(&seeded).Error)

	keys := make([]string, 0, len(contract.Permissions))
	for _, permission := range contract.Permissions {
		keys = append(keys, permission.Name)
		if _, local := apiLocalPermissions[permission.Name]; local {
			require.Falsef(t, enum.AllPermissions[enum.Permission(permission.Name)],
				"%s ya está en enum.AllPermissions: sácala de apiLocalPermissions", permission.Name)
			continue
		}
		require.Truef(t, enum.AllPermissions[enum.Permission(permission.Name)],
			"%s no está en enum.AllPermissions", permission.Name)
	}
	require.ElementsMatch(t, keys, seeded, "iam.permissions lleva exactamente las claves del contrato")
}

// routeScopePermissions son los grants que no exige el middleware de la ruta,
// pero que el handler lee en el token para acotar la respuesta: `GET /assessments`
// lee `content.assessments.create` (`IsResourceAuthor`) para mostrar solo las
// evaluaciones propias del docente (HU-02.5, propuesta 2); y aprobar lee el sello
// de unidad además del de escuela, que es el de su fila (AR-05.1).
var routeScopePermissions = map[string]string{
	next.PermAssessmentsCreate:  assessmentsPath,
	next.PermApproveUnitTeacher: joinRequestApprovePath,
	next.PermApproveUnitStudent: joinRequestApprovePath,
}

// menuOnlyPermissions son permisos que abren una entrada de menú y una pantalla
// del contrato (como `dashboard.view`), sin ser exigidos por una ruta de datos
// propia (el tablero pide datos a `/api/v1/guardians/me/stats`, que exige los
// dos `:own` del representante).
var menuOnlyPermissions = map[string]string{
	next.PermDashboardView: next.ScreenGuardianDashboardKey,
}

// TestEveryGrantIsUsedByAnAllowedCell afirma que la línea no siembra un grant
// «por si acaso»: cada uno abre al menos una celda permitida de routeTable (o
// acota una ruta permitida en routeScopePermissions, o abre una pantalla en
// menuOnlyPermissions). El comodín de super_admin queda exento.
func TestEveryGrantIsUsedByAnAllowedCell(t *testing.T) {
	contract := next.BuildContract()
	roleNames := map[string]string{}
	for _, role := range contract.Roles {
		roleNames[role.ID.String()] = role.Name
	}
	screenPerms := map[string]string{}
	for _, s := range contract.Screens {
		if s.RequiredPermission != nil {
			screenPerms[s.ScreenKey] = *s.RequiredPermission
		}
	}

	for _, grant := range contract.Grants {
		if grant.Pattern == next.GrantAll {
			continue
		}
		role := roleNames[grant.RoleID.String()]
		used := false
		if screenKey, ok := menuOnlyPermissions[grant.Pattern]; ok && screenPerms[screenKey] == grant.Pattern {
			used = true
		}
		scopedPath := routeScopePermissions[grant.Pattern]
		for _, r := range routeTable {
			if !r.allows(role) {
				continue
			}
			if r.Permission == grant.Pattern || (scopedPath != "" && r.Path == scopedPath) {
				used = true
			}
		}
		require.Truef(t, used, "el grant %s de %s no abre ninguna celda de la tabla", grant.Pattern, role)
	}
}

// TestEveryScreenPointsAtARouteOfTheTable afirma que cada ruta que una
// instancia declara es una ruta de la tabla. Por SDUI total: su api_base_path,
// o el api_base_path con su item_path cuando lo trae (el detalle no lista), y
// el download_path de sus secciones cuando lo trae. Por la vía combinada: las
// tres rutas de la toma (`start_path`, `answer_path`, `submit_path`) en patrón
// `take`, y las tres de revisión (`detail_path`, `review_answer_path`,
// `finalize_path`) en `review`. Y que su permiso lo exige alguna ruta.
func TestEveryScreenPointsAtARouteOfTheTable(t *testing.T) {
	inTable := func(path string) bool {
		for _, r := range routeTable {
			if routeShape(r.Path) == routeShape(path) {
				return true
			}
		}
		return false
	}
	inTableAction := func(method, path, perm string) bool {
		wantShape := routeShape(path)
		for _, r := range routeTable {
			if r.Method == method && routeShape(r.Path) == wantShape && r.Permission == perm {
				return true
			}
		}
		return false
	}

	contract := next.BuildContract()
	templatePattern := map[string]string{}
	for _, tpl := range contract.Templates {
		templatePattern[tpl.ID.String()] = tpl.Pattern
	}
	screensByKey := map[string]struct{ requiredPermission *string }{}
	for _, screen := range contract.Screens {
		screensByKey[screen.ScreenKey] = struct{ requiredPermission *string }{requiredPermission: screen.RequiredPermission}
	}

	for _, screen := range contract.Screens {
		var slot struct {
			Rendering   string `json:"rendering"`
			APIBasePath string `json:"api_base_path"`
			ItemPath    string `json:"item_path"`
			Files       *struct {
				DownloadPath string `json:"download_path"`
			} `json:"files"`
			ActionsAdded []struct {
				ID         string `json:"id"`
				Permission string `json:"permission"`
				Opens      string `json:"opens"`
				Request    *struct {
					Method string `json:"method"`
					Path   string `json:"path"`
				} `json:"request"`
			} `json:"actions_added"`
			StartPath        string `json:"start_path"`
			AnswerPath       string `json:"answer_path"`
			SubmitPath       string `json:"submit_path"`
			DetailPath       string `json:"detail_path"`
			ReviewAnswerPath string `json:"review_answer_path"`
			FinalizePath     string `json:"finalize_path"`
			StatsPath        string `json:"stats_path"`
		}
		require.NoError(t, json.Unmarshal(screen.SlotData, &slot), screen.ScreenKey)

		if slot.Rendering == next.RenderingCombined {
			pattern := templatePattern[screen.TemplateID.String()]
			var requiredPaths map[string]string
			switch pattern {
			case "take":
				requiredPaths = map[string]string{
					"start_path":  slot.StartPath,
					"answer_path": slot.AnswerPath,
					"submit_path": slot.SubmitPath,
				}
			case "review":
				requiredPaths = map[string]string{
					"detail_path":        slot.DetailPath,
					"review_answer_path": slot.ReviewAnswerPath,
					"finalize_path":      slot.FinalizePath,
				}
			case "dashboard":
				requiredPaths = map[string]string{
					"stats_path": slot.StatsPath,
				}
			default:
				t.Fatalf("%s: patrón combinado desconocido %q", screen.ScreenKey, pattern)
			}
			for key, path := range requiredPaths {
				require.NotEmptyf(t, path, "%s: falta la ruta combinada %s", screen.ScreenKey, key)
				require.Truef(t, inTable(path), "%s: %s (%q) no es una ruta de la tabla", screen.ScreenKey, key, path)
			}
			for _, act := range slot.ActionsAdded {
				if act.Opens == "" {
					continue
				}
				target, ok := screensByKey[act.Opens]
				require.Truef(t, ok, "%s: acción %q abre pantalla %q fuera del contrato", screen.ScreenKey, act.ID, act.Opens)
				require.NotNilf(t, target.requiredPermission, "%s: pantalla destino %q sin required_permission", screen.ScreenKey, act.Opens)
				require.Equalf(t, *target.requiredPermission, act.Permission,
					"%s: acción %q pide permiso %q pero %q exige %q",
					screen.ScreenKey, act.ID, act.Permission, act.Opens, *target.requiredPermission)
			}
			requirePermissionInTable(t, screen.ScreenKey, screen.RequiredPermission)
			continue
		}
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

		for _, act := range slot.ActionsAdded {
			if act.Request != nil {
				reqPath := slot.APIBasePath + routePattern(act.Request.Path)
				require.Truef(t, inTableAction(act.Request.Method, reqPath, act.Permission),
					"%s: acción %q pide %s %q con permiso %q fuera de la tabla",
					screen.ScreenKey, act.ID, act.Request.Method, reqPath, act.Permission)
			}
			if act.Opens == "" {
				continue
			}
			target, ok := screensByKey[act.Opens]
			require.Truef(t, ok, "%s: acción %q abre pantalla %q fuera del contrato", screen.ScreenKey, act.ID, act.Opens)
			require.NotNilf(t, target.requiredPermission, "%s: pantalla destino %q sin required_permission", screen.ScreenKey, act.Opens)
			require.Equalf(t, *target.requiredPermission, act.Permission,
				"%s: acción %q pide permiso %q pero %q exige %q",
				screen.ScreenKey, act.ID, act.Permission, act.Opens, *target.requiredPermission)
		}

		requirePermissionInTable(t, screen.ScreenKey, screen.RequiredPermission)
	}
}

// requirePermissionInTable afirma que el permiso de una pantalla lo exige
// alguna ruta de la tabla (o es un permiso exclusivo de menú/pantalla en menuOnlyPermissions).
func requirePermissionInTable(t *testing.T, screenKey string, permission *string) {
	t.Helper()
	if permission != nil && menuOnlyPermissions[*permission] == screenKey {
		return
	}
	for _, r := range routeTable {
		if permission != nil && r.Permission == *permission {
			return
		}
	}
	t.Fatalf("%s: su permiso no lo exige ninguna ruta de la tabla", screenKey)
}

// routePattern pasa los marcadores del slot_data ({id}) a los de la tabla (:id).
func routePattern(path string) string {
	return placeholder.ReplaceAllString(path, ":$1")
}

// routeShape quita la query (p. ej. `?subject_id={subject_id}` en una lista
// hija) y borra el nombre de cada marcador, del slot_data ({attempt_id}) o de
// la tabla (:id): dos rutas casan si solo difieren en cómo llaman al id.
func routeShape(path string) string {
	if before, _, ok := strings.Cut(path, "?"); ok {
		path = before
	}
	return anyMarker.ReplaceAllString(path, ":")
}

var (
	placeholder = regexp.MustCompile(`\{([a-z_]+)\}`)
	anyMarker   = regexp.MustCompile(`\{[a-z_]+\}|:[a-z_]+`)
)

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
// Anuncios y Contenido › Evaluaciones (HU-02.5), y la estudiante Contenido ›
// Materiales (HU-02.1) y Mis evaluaciones (HU-02.2), en ese orden, con las
// claves y los iconos del seed.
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
	requireBranch := func(branch menuItem, root, rootName, rootIcon string, leaves ...menuItem) {
		t.Helper()
		require.Equal(t, root, branch.Key)
		require.Equal(t, rootName, branch.DisplayName)
		require.Equal(t, rootIcon, branch.Icon)
		require.Len(t, branch.Children, len(leaves))
		for i, leaf := range leaves {
			require.Equal(t, leaf.Key, branch.Children[i].Key)
			require.Equal(t, leaf.DisplayName, branch.Children[i].DisplayName)
			require.Equal(t, leaf.Icon, branch.Children[i].Icon)
		}
	}

	teacherMenu := menuOf(teacherSession(t).AccessToken)
	require.Len(t, teacherMenu, 2)
	requireBranch(teacherMenu[0],
		next.ResourceAcademicKey, "Académico", "graduation-cap",
		menuItem{Key: next.ResourceAnnouncementsKey, DisplayName: "Anuncios", Icon: "bullhorn"})
	requireBranch(teacherMenu[1],
		next.ResourceContentKey, "Contenido", "book-open",
		menuItem{Key: next.ResourceAssessmentsKey, DisplayName: "Evaluaciones", Icon: "clipboard"})

	studentMenu := menuOf(exchange(t, next.StudentEmail).AccessToken)
	require.Len(t, studentMenu, 1)
	requireBranch(studentMenu[0],
		next.ResourceContentKey, "Contenido", "book-open",
		menuItem{Key: next.ResourceMaterialsStudentKey, DisplayName: "Materiales", Icon: "book"},
		menuItem{Key: next.ResourceAssessmentsStudentKey, DisplayName: "Mis evaluaciones", Icon: "clipboard"})

	guardianMenu := menuOf(guardianSession(t).AccessToken)
	require.Len(t, guardianMenu, 2)
	requireBranch(guardianMenu[0],
		next.ResourceDashboardKey, "Inicio", "dashboard")
	requireBranch(guardianMenu[1],
		next.ResourceAcademicKey, "Académico", "graduation-cap",
		menuItem{Key: next.ResourceAnnouncementsKey, DisplayName: "Anuncios", Icon: "bullhorn"},
		menuItem{Key: next.ResourceMyWardsGradesKey, DisplayName: "Notas", Icon: "award"},
		menuItem{Key: next.ResourceMyWardsAttendanceKey, DisplayName: "Asistencia", Icon: "check-square"},
		menuItem{Key: next.ResourceMyWardsAssessmentsKey, DisplayName: "Evaluaciones", Icon: "clipboard"},
		menuItem{Key: next.ResourceMyWardsMaterialsKey, DisplayName: "Materiales", Icon: "book"})

	schoolAdminMenu := menuOf(schoolAdminSession(t).AccessToken)
	require.Len(t, schoolAdminMenu, 2)
	requireBranch(schoolAdminMenu[0],
		next.ResourceReportsKey, "Inicio", "dashboard")
	requireBranch(schoolAdminMenu[1],
		next.ResourceAcademicKey, "Académico", "graduation-cap",
		menuItem{Key: next.ResourceUnitsKey, DisplayName: "Unidades", Icon: "layers"},
		menuItem{Key: next.ResourcePeriodsKey, DisplayName: "Períodos", Icon: "calendar-range"},
		menuItem{Key: next.ResourceSubjectsKey, DisplayName: "Materias", Icon: "book"},
		menuItem{Key: next.ResourceMembershipsKey, DisplayName: "Miembros", Icon: "user-plus"},
		menuItem{Key: next.ResourceAnnouncementsKey, DisplayName: "Anuncios", Icon: "bullhorn"},
		menuItem{Key: next.ResourceInvitationsKey, DisplayName: "Invitaciones", Icon: "ticket"},
		menuItem{Key: next.ResourceJoinRequestsKey, DisplayName: "Solicitudes", Icon: "user-plus"})
}

// bundleScreen es lo que la suite lee de una pantalla del bundle.
type bundleScreen struct {
	SlotData map[string]json.RawMessage `json:"slot_data"`
}

// screenExpectation es lo que el bundle debe traer de una pantalla: las claves
// de slot_data, los valores que el cliente suplía en su contrato local, su ruta
// base ("" = la vía combinada, que no la lleva), su vía ("" = SDUI total) y el
// prefijo de las claves de sus acciones resueltas ("" = sin acciones).
type screenExpectation struct {
	slotKeys      []string
	slotValues    map[string]string
	apiBasePath   string
	rendering     string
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
		slotKeys: []string{"rendering", "write_mode", "api_prefix", "api_base_path", "item_path", "always_send", "fields", "actions"},
		slotValues: map[string]string{
			"write_mode":  `"queue"`,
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
			"files":      topicSectionsBlock,
		},
		apiBasePath:   next.MyMaterialsAPIBasePath,
		actionsPrefix: next.PermMaterialsStudentDownload,
	},
	next.ScreenAssignedAssessmentsListKey: {
		slotKeys: []string{"rendering", "api_prefix", "api_base_path", "pagination", "items_key", "total_key", "row_id_key", "columns"},
		slotValues: map[string]string{
			"api_prefix": `"learning"`,
			"pagination": `"none"`,
			"items_key":  `"assessments"`,
			"total_key":  `"total"`,
			"row_id_key": `"assessment.id"`,
		},
		apiBasePath: next.AssignedAssessmentsAPIBasePath,
	},
	next.ScreenAssessmentTakeKey: {
		slotKeys: []string{"rendering", "api_prefix", "start_path", "answer_path", "submit_path", "confirm_text", "finish_label", "actions"},
		slotValues: map[string]string{
			"api_prefix":  `"learning"`,
			"start_path":  `"` + next.AssessmentStartPath + `"`,
			"answer_path": `"` + next.AttemptAnswerPath + `"`,
			"submit_path": `"` + next.AttemptSubmitPath + `"`,
		},
		rendering:     next.RenderingCombined,
		actionsPrefix: next.PermAssessmentsStudentAttempt,
	},
	next.ScreenAssessmentResultKey: {
		slotKeys: []string{"rendering", "api_prefix", "api_base_path", "item_path", "attempts_path", "sections", "result"},
		slotValues: map[string]string{
			"api_prefix":    `"learning"`,
			"item_path":     `"` + next.AttemptResultsPath + `"`,
			"attempts_path": `"` + next.MyAttemptsPath + `"`,
			"sections":      `[]`,
		},
		apiBasePath: next.AttemptsAPIBasePath,
	},
	next.ScreenAssessmentsManagementListKey: {
		slotKeys: []string{"rendering", "api_prefix", "api_base_path", "pagination", "items_key", "total_key", "columns", "actions"},
		slotValues: map[string]string{
			"api_prefix": `"learning"`,
			"pagination": `{"page_param": "page", "size_param": "limit", "size": 20}`,
			"items_key":  `"assessments"`,
			"total_key":  `"total"`,
		},
		apiBasePath:   next.AssessmentsAPIBasePath,
		actionsPrefix: next.PermAssessmentsReview,
	},
	next.ScreenAssessmentReviewDashboardKey: {
		slotKeys: []string{"rendering", "api_prefix", "api_base_path", "pagination", "parent_param", "columns", "filters", "row_badges", "actions"},
		slotValues: map[string]string{
			"api_prefix":   `"learning"`,
			"pagination":   `"none"`,
			"parent_param": `"assessment_id"`,
		},
		apiBasePath:   next.AssessmentAttemptsAPIBasePath,
		actionsPrefix: next.PermAssessmentsReview,
	},
	next.ScreenAttemptReviewDetailKey: {
		slotKeys: []string{
			"rendering", "api_prefix", "detail_path", "review_answer_path", "finalize_path",
			"points_label", "feedback_label", "teacher_feedback_label",
			"ai_in_progress_notice", "cancelled_label", "rules", "actions",
		},
		slotValues: map[string]string{
			"api_prefix":         `"learning"`,
			"detail_path":        `"` + next.AttemptReviewDetailPath + `"`,
			"review_answer_path": `"` + next.AttemptReviewAnswerPath + `"`,
			"finalize_path":      `"` + next.AttemptReviewFinalizePath + `"`,

			// AR-06.16: la ruta para pedir la corrección a la IA y sus textos.
			"ai_review_path":      `"/api/v1/attempts/{attempt_id}/ai-review"`,
			"rubric_label":        `"Rúbrica"`,
			"options_label":       `"Opciones"`,
			"ai_reason_label":     `"Por qué la IA no la corrigió"`,
			"ai_off_notice":       `"La corrección con IA está apagada en tu escuela. Califica a mano."`,
			"ai_requested_notice": `"La corrección está pedida a la IA. Puede tardar; mientras tanto puedes calificar a mano."`,
			"ai_failed_notice":    `"La IA no pudo corregir este intento. Puedes volver a pedírsela o calificar a mano."`,
		},
		rendering:     next.RenderingCombined,
		actionsPrefix: next.PermAssessmentsReview,
	},
}

// TestBundleCarriesTheLineScreens afirma que los bundles del docente, la
// estudiante, el representante y el directivo llevan las pantallas de su rol
// (roleScreens, calculadas de la semilla) y ninguna más, con su slot_data
// completo y con las acciones resueltas; y que entre los cuatro están todas las
// de la línea.
func TestBundleCarriesTheLineScreens(t *testing.T) {
	require.Len(t, bundleExpectations, len(next.BuildContract().Screens), "cada pantalla de la línea lleva su expectativa")
	served := map[string]bool{}
	for role, s := range roleSessions(t) {
		t.Run(role, func(t *testing.T) {
			bundle := fetchBundle(t, s)
			own := roleScreens(t, role)
			require.ElementsMatch(t, own, slices.Collect(maps.Keys(bundle.Screens)), "el bundle lleva las pantallas de su rol y ninguna más")

			for _, key := range own {
				served[key] = true
				want, ok := bundleExpectations[key]
				require.Truef(t, ok, "%s no tiene expectativa", key)
				screen := bundle.Screens[key]
				for _, slotKey := range want.slotKeys {
					require.Containsf(t, screen.SlotData, slotKey, "%s: falta slot_data.%s", key, slotKey)
				}
				rendering := next.RenderingSDUI
				if want.rendering != "" {
					rendering = want.rendering
				}
				require.JSONEqf(t, `"`+rendering+`"`, string(screen.SlotData["rendering"]), key)
				if want.apiBasePath != "" {
					require.JSONEqf(t, `"`+want.apiBasePath+`"`, string(screen.SlotData["api_base_path"]), key)
				}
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
	require.Len(t, served, len(bundleExpectations), "toda pantalla de la línea le toca a algún rol")
}
