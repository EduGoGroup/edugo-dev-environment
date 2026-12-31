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

const (
	schoolStatsPath         = next.SchoolStatsAPIPath
	unitsPath               = next.UnitsAPIBasePath
	periodsPath             = next.PeriodsAPIBasePath
	periodByIDPath          = periodsPath + "/:id"
	periodActivatePath      = periodsPath + "/:id/activate"
	subjectsPath            = next.SubjectsAPIBasePath
	subjectByIDPath         = subjectsPath + "/:id"
	subjectOfferingsPath    = next.SubjectOfferingsAPIBasePath
	subjectOfferingByIDPath = subjectOfferingsPath + "/:id"
	membershipsByRolePath   = next.MembershipsByRoleAPIPath
)

var schoolAdminOnly = []string{next.RoleSchoolAdmin}

// schoolAdminRoutes son las rutas del directivo: indicadores de escuela y
// lista de unidades (AR-04.1), resolve del panel, las seis rutas de períodos
// (HU-04.3) y las diez de materias, sesiones y docentes (HU-04.4, incluida
// DELETE de materias denegada a todos los roles).
var schoolAdminRoutes = []route{
	{apiAcademic, http.MethodGet, schoolStatsPath, next.PermReportsStatsSchool, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodGet, unitsPath, next.PermContextBrowseUnits, http.StatusOK, schoolAdminOnly},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenSchoolAdminDashboardKey, "", http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodGet, periodsPath, next.PermPeriodsRead, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodGet, periodByIDPath, next.PermPeriodsRead, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodPost, periodsPath, next.PermPeriodsCreate, http.StatusCreated, schoolAdminOnly},
	{apiAcademic, http.MethodPut, periodByIDPath, next.PermPeriodsUpdate, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodPost, periodActivatePath, next.PermPeriodsActivate, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodDelete, periodByIDPath, "academic.periods.delete", http.StatusOK, nil},
	{apiAcademic, http.MethodGet, subjectsPath, next.PermSubjectsRead, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodPost, subjectsPath, next.PermSubjectsCreate, http.StatusCreated, schoolAdminOnly},
	{apiAcademic, http.MethodGet, subjectByIDPath, next.PermSubjectsRead, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodPut, subjectByIDPath, next.PermSubjectsUpdate, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodDelete, subjectByIDPath, "academic.subjects.delete", http.StatusOK, nil},
	{apiAcademic, http.MethodGet, subjectOfferingsPath, next.PermSubjectOfferingsRead, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodPost, subjectOfferingsPath, next.PermSubjectOfferingsCreate, http.StatusCreated, schoolAdminOnly},
	{apiAcademic, http.MethodGet, subjectOfferingByIDPath, next.PermSubjectOfferingsRead, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodPut, subjectOfferingByIDPath, next.PermSubjectOfferingsUpdate, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodGet, membershipsByRolePath, next.PermMembershipsRead, http.StatusOK, schoolAdminOnly},
}

func academicConcretePath(t *testing.T, r route) string {
	t.Helper()
	if path, ok := enrollConcretePath(t, r); ok {
		return path
	}
	if path, ok := admissionConcretePath(t, r); ok {
		return path
	}
	switch {
	case strings.HasPrefix(r.Path, periodsPath):
		return periodConcretePath(t, r)
	case strings.HasPrefix(r.Path, subjectsPath),
		strings.HasPrefix(r.Path, subjectOfferingsPath),
		r.Path == membershipsByRolePath:
		return subjectConcretePath(t, r)
	case strings.HasPrefix(r.Path, membershipsPath):
		return memberConcretePath(r)
	default:
		return unitConcretePath(t, r)
	}
}

func academicBody(r route) (any, bool) {
	if b, ok := periodBody(r); ok {
		return b, true
	}
	if b, ok := subjectBody(r); ok {
		return b, true
	}
	if b, ok := memberBody(r); ok {
		return b, true
	}
	if b, ok := enrollBody(r); ok {
		return b, true
	}
	if b, ok := admissionBody(r); ok {
		return b, true
	}
	return unitBody(r)
}

func init() {
	bundleExpectations[next.ScreenSchoolAdminDashboardKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "title", "page_title", "api_prefix", "stats_path",
			"metrics", "shortcuts_label", "error_title", "retry_label", "actions",
		},
		slotValues: map[string]string{
			"api_prefix":      `"academic"`,
			"stats_path":      `"` + next.SchoolStatsAPIPath + `"`,
			"title":           `"Inicio"`,
			"shortcuts_label": `"Ver"`,
			"error_title":     `"No se pudo cargar el resumen"`,
			"retry_label":     `"Reintentar"`,
		},
		rendering:     next.RenderingCombined,
		actionsPrefix: next.PermAnnouncementsRead,
	}
}

// requiresUnit indica si una ruta exige unidad activa en el contexto
// (`RequireActiveContext` antes de comprobar el permiso): toda ruta de
// learning y las de academic bajo `/api/v1/me/`.
func requiresUnit(r route) bool {
	return r.API == apiLearning || (r.API == apiAcademic && strings.HasPrefix(r.Path, "/api/v1/me/"))
}

// requireNoActiveUnit afirma el rechazo por falta de unidad (428 NO_ACTIVE_UNIT).
func requireNoActiveUnit(t *testing.T, label string, status int, raw []byte) {
	t.Helper()
	require.Equalf(t, http.StatusPreconditionRequired, status, "%s: %s", label, raw)
	var out struct {
		Code string `json:"code"`
	}
	require.NoError(t, json.Unmarshal(raw, &out), "%s: %s", label, raw)
	require.Equalf(t, "NO_ACTIVE_UNIT", out.Code, "%s: %s", label, raw)
}

// schoolAdminSession canjea a admin.sanignacio, que entra directo en San
// Ignacio sin unidad activa.
func schoolAdminSession(t *testing.T) session {
	t.Helper()
	s := exchange(t, next.SchoolAdminEmail)
	require.NotNil(t, s.ActiveContext, "el directivo debe entrar directo con contexto de escuela")
	require.Equal(t, next.RoleSchoolAdmin, s.ActiveContext.RoleName)
	require.Equal(t, next.SchoolSanIgnacioID, s.ActiveContext.SchoolID)
	require.Empty(t, s.ActiveContext.AcademicUnitID)
	return s
}

// TestSchoolAdminIdentityRoutes recorre los casos de identity del directivo
// (tabla del §2 de la AR-04.1) y afirma que los otros tres roles no ganan
// `reports.*` ni `context.*`.
func TestSchoolAdminIdentityRoutes(t *testing.T) {
	identity := roleflow.Get().Server

	t.Run("exchange resolves to San Ignacio without unit and with thirty-two grants", func(t *testing.T) {
		s := schoolAdminSession(t)
		require.Equal(t, next.ScreenSchoolAdminDashboardKey, s.ActiveContext.Landing)
		require.ElementsMatch(t, []string{
			next.PermAnnouncementsRead,
			next.PermAnnouncementsCreate,
			next.PermAnnouncementsUpdate,
			next.PermAnnouncementsDelete,
			next.PermReportsStatsSchool,
			next.PermContextBrowseUnits,
			next.PermUnitsRead,
			next.PermUnitsCreate,
			next.PermUnitsUpdate,
			next.PermUnitsDelete,
			next.PermPeriodsRead,
			next.PermPeriodsCreate,
			next.PermPeriodsUpdate,
			next.PermPeriodsActivate,
			next.PermSubjectsRead,
			next.PermSubjectsCreate,
			next.PermSubjectsUpdate,
			next.PermSubjectOfferingsRead,
			next.PermSubjectOfferingsCreate,
			next.PermSubjectOfferingsUpdate,
			next.PermMembershipsRead,
			next.PermMembershipsUpdate,
			next.PermSubjectOfferingsEnroll,
			next.PermInvitationsCreate,
			next.PermInvitationsRead,
			next.PermInvitationsRevoke,
			next.PermJoinRequestsRead,
			next.PermJoinRequestsReject,
			next.PermApproveSchoolTeacher,
			next.PermApproveSchoolStudent,
			next.PermApproveUnitTeacher,
			next.PermApproveUnitStudent,
		}, s.ActiveContext.Grants.Allow)
	})

	t.Run("units for San Ignacio return three units and Academy zero", func(t *testing.T) {
		s := schoolAdminSession(t)

		type unitsResp struct {
			Units []struct {
				ID string `json:"id"`
			} `json:"units"`
			Total int `json:"total"`
		}

		status, raw := roleflow.GetJSON(t, identity,
			"/api/v1/auth/contexts/schools/"+next.SchoolSanIgnacioID+"/units", s.AccessToken)
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		var si unitsResp
		require.NoError(t, json.Unmarshal(raw, &si), "%s", raw)
		require.Equal(t, 3, si.Total)
		require.Len(t, si.Units, 3)
		require.ElementsMatch(t, []string{next.UnitSanIgnacioRootID, next.UnitFifthAID, next.UnitFifthBID},
			[]string{si.Units[0].ID, si.Units[1].ID, si.Units[2].ID})

		status, raw = roleflow.GetJSON(t, identity,
			"/api/v1/auth/contexts/schools/"+next.SchoolAcademyID+"/units", s.AccessToken)
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		var ac unitsResp
		require.NoError(t, json.Unmarshal(raw, &ac), "%s", raw)
		require.Equal(t, 0, ac.Total)
		require.Empty(t, ac.Units)
	})

	t.Run("re-exchange with desired_context school preserves context without unit", func(t *testing.T) {
		status, raw := roleflow.Exchange(t, identity, next.SchoolAdminEmail, &roleflow.DesiredContext{
			SchoolID: next.SchoolSanIgnacioID,
		})
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		s := parseSession(t, raw)
		require.NotNil(t, s.ActiveContext)
		require.Equal(t, next.RoleSchoolAdmin, s.ActiveContext.RoleName)
		require.Equal(t, next.SchoolSanIgnacioID, s.ActiveContext.SchoolID)
		require.Empty(t, s.ActiveContext.AcademicUnitID)
		require.Equal(t, next.ScreenSchoolAdminDashboardKey, s.ActiveContext.Landing)
	})

	t.Run("other roles do not gain reports or context grants", func(t *testing.T) {
		others := []session{
			teacherSession(t),
			exchange(t, next.StudentEmail),
			guardianSession(t),
		}
		for _, s := range others {
			for _, g := range s.ActiveContext.Grants.Allow {
				require.Falsef(t, strings.HasPrefix(g, "reports.") ||
					strings.HasPrefix(g, "context.") ||
					strings.HasPrefix(g, "academic.units.") ||
					strings.HasPrefix(g, "academic.periods.") ||
					strings.HasPrefix(g, "academic.subjects.") ||
					strings.HasPrefix(g, "academic.subject_offerings.") ||
					strings.HasPrefix(g, "academic.memberships.") ||
					strings.HasPrefix(g, "academic.invitations.") ||
					strings.HasPrefix(g, "academic.join_request"),
					"el rol %s no debe recibir %q", s.ActiveContext.RoleName, g)
			}
		}
	})
}

// TestSchoolAdminRouteBitesWithoutTheGrant es el caso rojo del directivo: sin
// `reports.stats.school`, GET /api/v1/stats/school responde 403.
func TestSchoolAdminRouteBitesWithoutTheGrant(t *testing.T) {
	db := roleflow.Get().DB

	var grant entities.RoleGrant
	require.NoError(t, db.Where("role_id = ? AND pattern = ?", next.RoleSchoolAdminID, next.PermReportsStatsSchool).
		First(&grant).Error)
	require.NoError(t, db.Delete(&grant).Error)
	t.Cleanup(func() { require.NoError(t, db.Create(&grant).Error) })

	admin := schoolAdminSession(t)
	require.NotContains(t, admin.ActiveContext.Grants.Allow, next.PermReportsStatsSchool)

	status, raw := call(t, academic(t), http.MethodGet, schoolStatsPath, admin.AccessToken, nil)
	requireDenied(t, "directivo sin reports.stats.school", status, raw)
	t.Logf("rojo, como debe: status=%d body=%s", status, raw)
}
