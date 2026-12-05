//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/entities"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

// route es una fila de la tabla «Rutas y permisos» de la ficha AR-02.2.
// Permission vacío = la ruta solo exige JWT. Allowed dice qué roles pasan; el
// resto recibe 403 INSUFFICIENT_PERMISSIONS.
type route struct {
	Method     string
	Path       string // con :id donde va el anuncio
	Permission string
	OK         int
	Allowed    []string
}

const announcementsPath = "/api/v1/announcements"

// routeTable son las rutas de platform de la tabla. Las de identity (canje y
// contextos) se recorren aparte porque no llevan permiso.
var routeTable = []route{
	{http.MethodGet, "/api/v1/menu", "", http.StatusOK, []string{next.RoleTeacher, next.RoleStudent}},
	{http.MethodGet, "/api/v1/sync/bundle", "", http.StatusOK, []string{next.RoleTeacher, next.RoleStudent}},
	{http.MethodPost, "/api/v1/sync/delta", "", http.StatusOK, []string{next.RoleTeacher, next.RoleStudent}},
	{http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenAnnouncementsListKey, "", http.StatusOK, []string{next.RoleTeacher, next.RoleStudent}},
	{http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenAnnouncementFormKey, "", http.StatusOK, []string{next.RoleTeacher, next.RoleStudent}},
	{http.MethodGet, announcementsPath, next.PermAnnouncementsRead, http.StatusOK, []string{next.RoleTeacher}},
	{http.MethodGet, announcementsPath + "/:id", next.PermAnnouncementsRead, http.StatusOK, []string{next.RoleTeacher}},
	{http.MethodPost, announcementsPath, next.PermAnnouncementsCreate, http.StatusCreated, []string{next.RoleTeacher}},
	{http.MethodPut, announcementsPath + "/:id", next.PermAnnouncementsUpdate, http.StatusOK, []string{next.RoleTeacher}},
	{http.MethodDelete, announcementsPath + "/:id", next.PermAnnouncementsDelete, http.StatusNoContent, []string{next.RoleTeacher}},
}

func (r route) allows(role string) bool {
	for _, allowed := range r.Allowed {
		if allowed == role {
			return true
		}
	}
	return false
}

// body es el cuerpo que la ruta necesita para pasar la validación.
func (r route) body() any {
	switch {
	case r.Method == http.MethodPost && r.Path == announcementsPath:
		return map[string]any{"title": "next_line_routes", "body": "cuerpo", "scope": "school"}
	case r.Method == http.MethodPut:
		return map[string]any{"title": "next_line_routes (editado)"}
	case r.Method == http.MethodPost:
		return map[string]any{"hashes": map[string]string{}}
	}
	return nil
}

// createAnnouncement crea un anuncio propio del docente y devuelve su id.
func createAnnouncement(t *testing.T, bearer string) string {
	t.Helper()
	status, raw := call(t, platform(t), http.MethodPost, announcementsPath, bearer,
		map[string]any{"title": "next_line_routes propio", "body": "cuerpo", "scope": "school"})
	require.Equalf(t, http.StatusCreated, status, "crear anuncio: %s", raw)
	var out struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(raw, &out))
	require.NotEmpty(t, out.ID, "anuncio sin id: %s", raw)
	return out.ID
}

// TestIdentityRoutes recorre las filas de identity: el canje (los tres roles) y
// los contextos (docente y estudiante).
func TestIdentityRoutes(t *testing.T) {
	identity := roleflow.Get().Server

	t.Run("teacher exchange leaves the school to choose", func(t *testing.T) {
		s := exchange(t, next.TeacherEmail)
		require.Nil(t, s.ActiveContext, "con dos escuelas el canje no elige contexto")
		require.Len(t, s.Schools, 2)
	})

	t.Run("student exchange resolves alone with no grants", func(t *testing.T) {
		s := exchange(t, next.StudentEmail)
		require.NotNil(t, s.ActiveContext, "con una escuela y un aula el canje entra directo")
		require.Equal(t, next.RoleStudent, s.ActiveContext.RoleName)
		require.Equal(t, next.SchoolSanIgnacioID, s.ActiveContext.SchoolID)
		require.Equal(t, next.UnitFifthAID, s.ActiveContext.AcademicUnitID)
		require.Empty(t, s.ActiveContext.Grants.Allow, "la estudiante no lleva grants hasta la HU-02.1")
		// Medición 5 de la ficha: el rol y la escuela no traen landing, así que
		// la cascada cae en el valor por defecto de identity, que no es una
		// pantalla de la línea. El cliente Rust no lo lee; lo corrige la HU-02.1.
		require.Equal(t, "dashboard-home", s.ActiveContext.Landing)
	})

	t.Run("super_admin exchange", func(t *testing.T) {
		exchange(t, next.SuperEmail)
	})

	sessions := map[string]session{
		next.RoleTeacher: teacherSession(t),
		next.RoleStudent: exchange(t, next.StudentEmail),
	}
	require.Equal(t, next.ScreenAnnouncementsListKey, sessions[next.RoleTeacher].ActiveContext.Landing)
	require.ElementsMatch(t,
		[]string{next.PermAnnouncementsRead, next.PermAnnouncementsCreate, next.PermAnnouncementsUpdate, next.PermAnnouncementsDelete},
		sessions[next.RoleTeacher].ActiveContext.Grants.Allow)

	for role, s := range sessions {
		t.Run(role+" contexts", func(t *testing.T) {
			status, raw := roleflow.GetJSON(t, identity, "/api/v1/auth/contexts", s.AccessToken)
			require.Equalf(t, http.StatusOK, status, "%s", raw)

			status, raw = roleflow.GetJSON(t, identity,
				"/api/v1/auth/contexts/schools/"+next.SchoolSanIgnacioID+"/units", s.AccessToken)
			require.Equalf(t, http.StatusOK, status, "%s", raw)

			status, raw = roleflow.SwitchSubject(t, identity, s.AccessToken, "",
				next.SchoolSanIgnacioID, next.UnitFifthAID)
			require.Equalf(t, http.StatusOK, status, "%s", raw)
		})
	}
}

// TestRouteTable recorre routeTable celda a celda, por rol. Permitida = el
// status de la tabla; denegada = 403 con INSUFFICIENT_PERMISSIONS.
func TestRouteTable(t *testing.T) {
	sessions := map[string]session{
		next.RoleTeacher: teacherSession(t),
		next.RoleStudent: exchange(t, next.StudentEmail),
	}

	for _, r := range routeTable {
		for role, s := range sessions {
			t.Run(role+" "+r.Method+" "+r.Path, func(t *testing.T) {
				path := r.Path
				if strings.Contains(path, ":id") {
					// El PUT y el DELETE van sobre un anuncio propio creado aquí.
					path = strings.Replace(path, ":id", createAnnouncement(t, sessions[next.RoleTeacher].AccessToken), 1)
				}
				status, raw := call(t, platform(t), r.Method, path, s.AccessToken, r.body())
				if r.allows(role) {
					require.Equalf(t, r.OK, status, "%s", raw)
					return
				}
				requireDenied(t, role+" "+r.Method+" "+r.Path, status, raw)
			})
		}
	}
}

// TestSeededAnnouncements afirma las dos filas sembradas: el docente lee la
// suya y no puede editar la de otra autora (403 de autoría, sin code).
func TestSeededAnnouncements(t *testing.T) {
	teacher := teacherSession(t)

	status, raw := call(t, platform(t), http.MethodGet, announcementsPath+"/"+next.AnnouncementMathTestID, teacher.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)

	status, raw = call(t, platform(t), http.MethodPut, announcementsPath+"/"+next.AnnouncementOtherAuthorID,
		teacher.AccessToken, map[string]any{"title": "no debería cambiar"})
	require.Equalf(t, http.StatusForbidden, status, "%s", raw)
	require.Contains(t, string(raw), "not the author of this announcement")
	require.NotContains(t, string(raw), codeInsufficientPermissions)

	var title string
	require.NoError(t, roleflow.Get().DB.Raw(
		"SELECT title FROM academic.announcements WHERE id = ?", next.AnnouncementOtherAuthorID).Scan(&title).Error)
	require.Equal(t, next.OtherAuthorAnnouncementTitle, title)
}

// TestRouteTableBitesWithoutTheGrant es el caso rojo de la tabla: sin el grant
// de lectura, la celda que la tabla da por permitida al docente responde 403.
// El grant se quita antes del canje (los grants viajan en el Context Token) y
// se repone al terminar.
func TestRouteTableBitesWithoutTheGrant(t *testing.T) {
	db := roleflow.Get().DB

	var grant entities.RoleGrant
	require.NoError(t, db.Where("role_id = ? AND pattern = ?", next.RoleTeacherID, next.PermAnnouncementsRead).
		First(&grant).Error)
	require.NoError(t, db.Delete(&grant).Error)
	t.Cleanup(func() { require.NoError(t, db.Create(&grant).Error) })

	teacher := teacherSession(t)
	require.NotContains(t, teacher.ActiveContext.Grants.Allow, next.PermAnnouncementsRead)

	status, raw := call(t, platform(t), http.MethodGet, announcementsPath, teacher.AccessToken, nil)
	requireDenied(t, "docente sin el grant de lectura", status, raw)
}
