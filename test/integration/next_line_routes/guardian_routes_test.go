//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/entities"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

const (
	wardGradesPath              = "/api/v1/me/wards/grades"
	wardAttendancePath          = "/api/v1/me/wards/attendance"
	wardAssessmentsPath         = "/api/v1/me/wards/assessments"
	wardAssessmentResultPath    = "/api/v1/me/wards/assessments/:assessment_id/result"
	wardMaterialsPath           = "/api/v1/me/wards/materials"
	wardMaterialDetailPath      = "/api/v1/me/wards/materials/:material_id"
	wardMaterialDownloadURLPath = "/api/v1/me/wards/materials/:material_id/sections/:section_id/download-url"
	guardianStatsPath           = "/api/v1/guardians/me/stats"
)

// wardRoutes son las rutas de acudido (academic + learning) y sus resolve en
// platform: abiertas para guardian (200) y 403 para los demás roles; un resolve
// de una pantalla ajena responde 404 (AR-06.22).
var wardRoutes = []route{
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenWardGradesListKey, "", http.StatusOK, []string{next.RoleGuardian}},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenWardAttendanceListKey, "", http.StatusOK, []string{next.RoleGuardian}},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenWardAssessmentsListKey, "", http.StatusOK, []string{next.RoleGuardian}},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenWardMaterialsListKey, "", http.StatusOK, []string{next.RoleGuardian}},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenAnnouncementDetailKey, "", http.StatusOK, announcementReaders},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenGuardianDashboardKey, "", http.StatusOK, []string{next.RoleGuardian}},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenWardMaterialDetailKey, "", http.StatusOK, []string{next.RoleGuardian}},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenWardAssessmentResultKey, "", http.StatusOK, []string{next.RoleGuardian}},
	{apiAcademic, http.MethodGet, wardGradesPath, next.PermMyWardsGradesReadOwn, http.StatusOK, []string{next.RoleGuardian}},
	{apiAcademic, http.MethodGet, wardAttendancePath, next.PermMyWardsAttendanceReadOwn, http.StatusOK, []string{next.RoleGuardian}},
	{apiLearning, http.MethodGet, wardAssessmentsPath, next.PermMyWardsAssessmentsReadOwn, http.StatusOK, []string{next.RoleGuardian}},
	{apiLearning, http.MethodGet, wardAssessmentResultPath, next.PermMyWardsAssessmentsReadOwn, http.StatusOK, []string{next.RoleGuardian}},
	{apiLearning, http.MethodGet, wardMaterialsPath, next.PermMyWardsMaterialsReadOwn, http.StatusOK, []string{next.RoleGuardian}},
	{apiLearning, http.MethodGet, wardMaterialDetailPath, next.PermMyWardsMaterialsReadOwn, http.StatusOK, []string{next.RoleGuardian}},
	{apiLearning, http.MethodGet, wardMaterialDownloadURLPath, next.PermMyWardsMaterialsDownload, http.StatusOK, []string{next.RoleGuardian}},
	{apiAcademic, http.MethodGet, guardianStatsPath, next.PermMyWardsGradesReadOwn, http.StatusOK, []string{next.RoleGuardian}},
}

// guardianSession canjea a tutor.mendoza, que entra directo con Sofía en San
// Ignacio · 5to A.
func guardianSession(t *testing.T) session {
	t.Helper()
	s := exchange(t, next.GuardianMendozaEmail)
	require.NotNil(t, s.ActiveContext, "mendoza debe entrar directo con contexto")
	require.Equal(t, next.RoleGuardian, s.ActiveContext.RoleName)
	return s
}

// TestGuardianIdentityRoutes recorre los casos de identity del representante
// (tabla del §2 de la AR-03.1), uno por subtest.
func TestGuardianIdentityRoutes(t *testing.T) {
	identity := roleflow.Get().Server

	t.Run("mendoza exchange resolves directly to Sofia in San Ignacio 5to A", func(t *testing.T) {
		s := exchange(t, next.GuardianMendozaEmail)
		require.Empty(t, s.Schools)
		require.Len(t, s.Wards, 1)
		require.NotNil(t, s.ActiveContext)
		require.Equal(t, next.RoleGuardian, s.ActiveContext.RoleName)
		require.Equal(t, next.SchoolSanIgnacioID, s.ActiveContext.SchoolID)
		require.Equal(t, next.UnitFifthAID, s.ActiveContext.AcademicUnitID)
		require.Equal(t, "5to A", s.ActiveContext.AcademicUnitName)
		require.Equal(t, next.ScreenGuardianDashboardKey, s.ActiveContext.Landing)
		require.ElementsMatch(t, []string{
			next.PermAnnouncementsRead,
			next.PermMyWardsGradesReadOwn,
			next.PermMyWardsAttendanceReadOwn,
			next.PermMyWardsAssessmentsReadOwn,
			next.PermMyWardsMaterialsReadOwn,
			next.PermDashboardView,
			next.PermMyWardsMaterialsDownload,
		}, s.ActiveContext.Grants.Allow)
		require.Equal(t, next.StudentUserID, s.ActiveContext.SubjectStudentID)
		require.Equal(t, roleflow.ActorModeWard, s.ActiveContext.ActorMode)
	})

	t.Run("castro exchange leaves active_context nil with two wards", func(t *testing.T) {
		s := exchange(t, next.GuardianCastroEmail)
		require.Nil(t, s.ActiveContext)
		require.Empty(t, s.Schools)
		require.Len(t, s.Wards, 2)

		wardsByID := map[string]roleflow.Ward{}
		for _, w := range s.Wards {
			wardsByID[w.StudentID] = w
		}
		carlos, ok := wardsByID[next.StudentCarlosUserID]
		require.True(t, ok, "falta Carlos en wards")
		require.Len(t, carlos.Schools, 2)

		diego, ok := wardsByID[next.StudentDiegoUserID]
		require.True(t, ok, "falta Diego en wards")
		require.Len(t, diego.Schools, 1)
		require.Equal(t, next.SchoolSanIgnacioID, diego.Schools[0].ID)
	})

	t.Run("castro switch-context with ward Diego enters San Ignacio 5to A", func(t *testing.T) {
		castro := exchange(t, next.GuardianCastroEmail)
		status, raw := roleflow.SwitchSubject(t, identity, castro.AccessToken,
			"ward:"+next.StudentDiegoUserID, "", "")
		require.Equalf(t, http.StatusOK, status, "%s", raw)

		s := parseSession(t, raw)
		require.NotNil(t, s.ActiveContext)
		require.Equal(t, next.RoleGuardian, s.ActiveContext.RoleName)
		require.Equal(t, next.SchoolSanIgnacioID, s.ActiveContext.SchoolID)
		require.Equal(t, next.UnitFifthAID, s.ActiveContext.AcademicUnitID)
		require.Equal(t, "5to A", s.ActiveContext.AcademicUnitName)
		require.Equal(t, next.StudentDiegoUserID, s.ActiveContext.SubjectStudentID)
		require.Equal(t, roleflow.ActorModeWard, s.ActiveContext.ActorMode)
	})

	t.Run("castro switch-context with ward Carlos handles multi-school selection", func(t *testing.T) {
		castro := exchange(t, next.GuardianCastroEmail)

		status, raw := roleflow.SwitchSubject(t, identity, castro.AccessToken,
			"ward:"+next.StudentCarlosUserID, "", "")
		require.Equalf(t, http.StatusConflict, status, "%s", raw)
		var conflict struct {
			Code       string            `json:"code"`
			Candidates []roleflow.School `json:"candidates"`
		}
		require.NoError(t, json.Unmarshal(raw, &conflict), "%s", raw)
		require.Equal(t, "CONTEXT_SCHOOL_REQUIRED", conflict.Code)
		require.Len(t, conflict.Candidates, 2)

		status, raw = roleflow.SwitchSubject(t, identity, castro.AccessToken,
			"ward:"+next.StudentCarlosUserID, next.SchoolSanIgnacioID, "")
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		si := parseSession(t, raw)
		require.NotNil(t, si.ActiveContext)
		require.Equal(t, next.SchoolSanIgnacioID, si.ActiveContext.SchoolID)
		require.Equal(t, next.UnitFifthAID, si.ActiveContext.AcademicUnitID)
		require.Equal(t, "5to A", si.ActiveContext.AcademicUnitName)

		status, raw = roleflow.SwitchSubject(t, identity, castro.AccessToken,
			"ward:"+next.StudentCarlosUserID, next.SchoolAcademyID, "")
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		ag := parseSession(t, raw)
		require.NotNil(t, ag.ActiveContext)
		require.Equal(t, next.SchoolAcademyID, ag.ActiveContext.SchoolID)
		require.Equal(t, next.UnitClassMondayID, ag.ActiveContext.AcademicUnitID)
		require.Equal(t, "Class Monday", ag.ActiveContext.AcademicUnitName)
	})

	t.Run("castro switch-context with unlinked ward Sofia returns 403", func(t *testing.T) {
		castro := exchange(t, next.GuardianCastroEmail)
		status, raw := roleflow.SwitchSubject(t, identity, castro.AccessToken,
			"ward:"+next.StudentUserID, next.SchoolSanIgnacioID, "")
		require.Equalf(t, http.StatusForbidden, status, "%s", raw)
		var out struct {
			Code string `json:"code"`
		}
		require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
		require.Equal(t, "GUARDIAN_LINK_NOT_FOUND", out.Code)
	})

	t.Run("units for ward Carlos return one unit per school", func(t *testing.T) {
		castro := exchange(t, next.GuardianCastroEmail)
		for _, tc := range []struct {
			schoolID, wantUnitID, wantName string
		}{
			{next.SchoolSanIgnacioID, next.UnitFifthAID, "5to A"},
			{next.SchoolAcademyID, next.UnitClassMondayID, "Class Monday"},
		} {
			status, raw := roleflow.GetJSON(t, identity,
				"/api/v1/auth/contexts/schools/"+tc.schoolID+"/units?subject=ward:"+next.StudentCarlosUserID,
				castro.AccessToken)
			require.Equalf(t, http.StatusOK, status, "%s", raw)
			var out struct {
				Units []struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"units"`
				Total int `json:"total"`
			}
			require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
			require.Equal(t, 1, out.Total)
			require.Len(t, out.Units, 1)
			require.Equal(t, tc.wantUnitID, out.Units[0].ID)
			require.Equal(t, tc.wantName, out.Units[0].Name)
		}
	})

	t.Run("castro re-exchange with desired_context preserves ward, school and unit", func(t *testing.T) {
		status, raw := roleflow.Exchange(t, identity, next.GuardianCastroEmail, &roleflow.DesiredContext{
			Subject:        "ward:" + next.StudentCarlosUserID,
			SchoolID:       next.SchoolAcademyID,
			AcademicUnitID: next.UnitClassMondayID,
		})
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		s := parseSession(t, raw)
		require.NotNil(t, s.ActiveContext)
		require.Equal(t, next.RoleGuardian, s.ActiveContext.RoleName)
		require.Equal(t, next.SchoolAcademyID, s.ActiveContext.SchoolID)
		require.Equal(t, next.UnitClassMondayID, s.ActiveContext.AcademicUnitID)
		require.Equal(t, "Class Monday", s.ActiveContext.AcademicUnitName)
		require.Equal(t, next.StudentCarlosUserID, s.ActiveContext.SubjectStudentID)
		require.Equal(t, roleflow.ActorModeWard, s.ActiveContext.ActorMode)
	})
}

// TestGuardianAnnouncementsByWard afirma la lista y GET /:id por escuela y
// rol: 5to A (`a3…02`) en San Ignacio (200), Academia (`a3…04`) en Academia
// (200) y el de docentes (`a3…03`) en 404 para el tutor.
func TestGuardianAnnouncementsByWard(t *testing.T) {
	identity := roleflow.Get().Server

	announcementIDs := func(bearer string) []string {
		status, raw := roleflow.GetJSON(t, platform(t), announcementsPath+"?page=1&per_page=100", bearer)
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		var out struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
		ids := make([]string, len(out.Data))
		for i, a := range out.Data {
			ids[i] = a.ID
		}
		return ids
	}
	assertDetailStatus := func(bearer, id string, want int) {
		t.Helper()
		status, raw := call(t, platform(t), http.MethodGet, announcementsPath+"/"+id, bearer, nil)
		require.Equalf(t, want, status, "GET /announcements/%s -> %s", id, raw)
	}

	mendoza := guardianSession(t)
	require.Equal(t, []string{next.AnnouncementMathTestID}, announcementIDs(mendoza.AccessToken))
	assertDetailStatus(mendoza.AccessToken, next.AnnouncementMathTestID, http.StatusOK)
	assertDetailStatus(mendoza.AccessToken, next.AnnouncementOtherAuthorID, http.StatusNotFound)

	castro := exchange(t, next.GuardianCastroEmail)
	status, raw := roleflow.SwitchSubject(t, identity, castro.AccessToken,
		"ward:"+next.StudentCarlosUserID, next.SchoolSanIgnacioID, "")
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	carlosIgnacio := parseSession(t, raw).AccessToken
	require.Equal(t, []string{next.AnnouncementMathTestID}, announcementIDs(carlosIgnacio))
	assertDetailStatus(carlosIgnacio, next.AnnouncementMathTestID, http.StatusOK)
	assertDetailStatus(carlosIgnacio, next.AnnouncementOtherAuthorID, http.StatusNotFound)

	status, raw = roleflow.SwitchSubject(t, identity, castro.AccessToken,
		"ward:"+next.StudentCarlosUserID, next.SchoolAcademyID, "")
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	carlosAcademy := parseSession(t, raw).AccessToken
	require.Equal(t, []string{next.AnnouncementAcademyParentsID}, announcementIDs(carlosAcademy))
	assertDetailStatus(carlosAcademy, next.AnnouncementAcademyParentsID, http.StatusOK)
	assertDetailStatus(carlosAcademy, next.AnnouncementMathTestID, http.StatusNotFound)
	assertDetailStatus(carlosAcademy, next.AnnouncementOtherAuthorID, http.StatusNotFound)
}

// TestGuardianRouteBitesWithoutTheGrant es el caso rojo del tutor: sin el
// grant de anuncios (academic.announcements.read), GET /api/v1/announcements da 403.
func TestGuardianRouteBitesWithoutTheGrant(t *testing.T) {
	db := roleflow.Get().DB

	var grant entities.RoleGrant
	require.NoError(t, db.Where("role_id = ? AND pattern = ?", next.RoleGuardianID, next.PermAnnouncementsRead).
		First(&grant).Error)
	require.NoError(t, db.Delete(&grant).Error)
	t.Cleanup(func() { require.NoError(t, db.Create(&grant).Error) })

	guardian := guardianSession(t)
	require.NotContains(t, guardian.ActiveContext.Grants.Allow, next.PermAnnouncementsRead)

	status, raw := call(t, platform(t), http.MethodGet, announcementsPath, guardian.AccessToken, nil)
	requireDenied(t, "tutor sin el grant de lectura", status, raw)
	t.Logf("rojo, como debe: status=%d body=%s", status, raw)
}

// TestGuardianWardRoutesBiteWithoutTheGrant verifica que sin cada grant `:own`,
// la ruta correspondiente de academic o learning devuelve 403.
func TestGuardianWardRoutesBiteWithoutTheGrant(t *testing.T) {
	db := roleflow.Get().DB
	cases := []struct {
		name, pattern, path string
		server              func(*testing.T) *httptest.Server
	}{
		{"sin_grant_grades", next.PermMyWardsGradesReadOwn, wardGradesPath, academic},
		{"sin_grant_attendance", next.PermMyWardsAttendanceReadOwn, wardAttendancePath, academic},
		{"sin_grant_assessments", next.PermMyWardsAssessmentsReadOwn, wardAssessmentsPath, learning},
		{"sin_grant_materials", next.PermMyWardsMaterialsReadOwn, wardMaterialsPath, learning},
		{"sin_grant_materials_download", next.PermMyWardsMaterialsDownload, "/api/v1/me/wards/materials/" + next.MaterialFractionsID + "/sections/" + next.BookSectionFractionsID + "/download-url", learning},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var grant entities.RoleGrant
			require.NoError(t, db.Where("role_id = ? AND pattern = ?", next.RoleGuardianID, tc.pattern).
				First(&grant).Error)
			require.NoError(t, db.Delete(&grant).Error)
			t.Cleanup(func() { require.NoError(t, db.Create(&grant).Error) })

			guardian := guardianSession(t)
			require.NotContains(t, guardian.ActiveContext.Grants.Allow, tc.pattern)

			status, raw := call(t, tc.server(t), http.MethodGet, tc.path, guardian.AccessToken, nil)
			requireDenied(t, "tutor sin "+tc.pattern, status, raw)
			t.Logf("rojo, como debe: status=%d body=%s", status, raw)
		})
	}
}

// TestGuardianSeededGradesAndAttendance verifica las respuestas reales de
// academic para Sofía, Carlos (San Ignacio y Academia, incluyendo 5.2) y Diego,
// así como el orden real de la asistencia y el sufijo UTC.
func TestGuardianSeededGradesAndAttendance(t *testing.T) {
	identity := roleflow.Get().Server
	castro := exchange(t, next.GuardianCastroEmail)

	switchCastro := func(studentID, schoolID string) string {
		status, raw := roleflow.SwitchSubject(t, identity, castro.AccessToken, "ward:"+studentID, schoolID, "")
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		return parseSession(t, raw).AccessToken
	}

	type gradeRow struct {
		SubjectName string   `json:"subject_name"`
		GradeValue  *float64 `json:"grade_value"`
		GradeLetter *string  `json:"grade_letter"`
		Notes       *string  `json:"notes"`
		FinalizedAt *string  `json:"finalized_at"`
		CreatedAt   string   `json:"created_at"`
		UpdatedAt   string   `json:"updated_at"`
	}
	type attRow struct {
		Date      string `json:"date"`
		Status    string `json:"status"`
		CreatedAt string `json:"created_at"`
	}

	contexts := []struct {
		name        string
		token       string
		wantSubj    string
		wantValue   float64
		wantLetter  string
		wantNotes   string
		wantFinal   bool
		wantAttRows [][2]string // [date, status] en el orden servido: date DESC
	}{
		{
			name:        "Sofia San Ignacio",
			token:       guardianSession(t).AccessToken,
			wantSubj:    "Matemáticas",
			wantValue:   6.0,
			wantLetter:  "B+",
			wantNotes:   "Progreso constante",
			wantFinal:   true,
			wantAttRows: [][2]string{{"2026-03-19", "late"}, {"2026-03-18", "present"}, {"2026-03-17", "present"}},
		},
		{
			name:        "Carlos San Ignacio",
			token:       switchCastro(next.StudentCarlosUserID, next.SchoolSanIgnacioID),
			wantSubj:    "Matemáticas",
			wantValue:   6.5,
			wantLetter:  "B+",
			wantNotes:   "Buen rendimiento",
			wantFinal:   true,
			wantAttRows: [][2]string{{"2026-03-19", "present"}, {"2026-03-18", "late"}, {"2026-03-17", "present"}},
		},
		{
			name:        "Carlos Academia (detailed)",
			token:       switchCastro(next.StudentCarlosUserID, next.SchoolAcademyID),
			wantSubj:    "English Basics A2",
			wantValue:   5.2,
			wantLetter:  "B",
			wantNotes:   "Buen avance oral",
			wantFinal:   false,
			wantAttRows: [][2]string{{"2026-03-23", "absent"}, {"2026-03-16", "present"}},
		},
		{
			name:        "Diego San Ignacio",
			token:       switchCastro(next.StudentDiegoUserID, next.SchoolSanIgnacioID),
			wantSubj:    "Matemáticas",
			wantValue:   5.0,
			wantLetter:  "C+",
			wantNotes:   "Debe mejorar",
			wantFinal:   false,
			wantAttRows: [][2]string{{"2026-03-18", "present"}, {"2026-03-17", "present"}},
		},
	}

	for _, tc := range contexts {
		t.Run(tc.name, func(t *testing.T) {
			status, raw := call(t, academic(t), http.MethodGet, wardGradesPath+"?page=1&limit=20", tc.token, nil)
			require.Equalf(t, http.StatusOK, status, "%s", raw)
			var gOut struct {
				Grades []gradeRow `json:"grades"`
				Total  int        `json:"total"`
			}
			require.NoError(t, json.Unmarshal(raw, &gOut), "%s", raw)
			require.Len(t, gOut.Grades, 1, "%s", raw)
			require.Equal(t, 1, gOut.Total)
			g := gOut.Grades[0]
			requireUTC(t, g.CreatedAt, g.UpdatedAt)
			require.Equal(t, tc.wantSubj, g.SubjectName)
			require.NotNil(t, g.GradeValue)
			require.InDelta(t, tc.wantValue, *g.GradeValue, 0.001)
			require.NotNil(t, g.GradeLetter)
			require.Equal(t, tc.wantLetter, *g.GradeLetter)
			require.NotNil(t, g.Notes)
			require.Equal(t, tc.wantNotes, *g.Notes)
			require.Equal(t, tc.wantFinal, g.FinalizedAt != nil)
			if g.FinalizedAt != nil {
				require.Equal(t, "2026-03-20T10:00:00Z", *g.FinalizedAt)
			}

			status, raw = call(t, academic(t), http.MethodGet, wardAttendancePath+"?page=1&limit=20", tc.token, nil)
			require.Equalf(t, http.StatusOK, status, "%s", raw)
			var aOut struct {
				Records []attRow `json:"records"`
				Total   int      `json:"total"`
			}
			require.NoError(t, json.Unmarshal(raw, &aOut), "%s", raw)
			var gotPairs [][2]string
			for _, r := range aOut.Records {
				gotPairs = append(gotPairs, [2]string{r.Date, r.Status})
				requireUTC(t, r.CreatedAt)
			}
			require.Equal(t, tc.wantAttRows, gotPairs)
			require.Equal(t, len(tc.wantAttRows), aOut.Total)
		})
	}
}

// TestGuardianSeededAssessmentsAndMaterials verifica el cierre de la deuda 105
// (tutor.mendoza ve exactamente los mismos materiales que Sofía en /me/materials,
// sin el material sin asignar e1…02) y el aislamiento por escuela de Carlos en
// materiales y evaluaciones.
func TestGuardianSeededAssessmentsAndMaterials(t *testing.T) {
	identity := roleflow.Get().Server
	type materialList struct {
		Materials []struct {
			ID           string `json:"id"`
			SectionCount int    `json:"section_count"`
			CreatedAt    string `json:"created_at"`
		} `json:"materials"`
		Total int `json:"total"`
	}
	type assessmentList struct {
		Assessments []struct {
			Assessment struct {
				ID string `json:"id"`
			} `json:"assessment"`
			DueDate    *string `json:"due_date"`
			AssignedAt string  `json:"assigned_at"`
		} `json:"assessments"`
		Total int `json:"total"`
	}

	readMaterials := func(path, token string) []string {
		status, raw := call(t, learning(t), http.MethodGet, path, token, nil)
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		var out materialList
		require.NotContains(t, string(raw), `"files"`)
		require.NotContains(t, string(raw), `"file_count"`)
		require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
		ids := make([]string, len(out.Materials))
		for i, m := range out.Materials {
			ids[i] = m.ID
			requireUTC(t, m.CreatedAt)
			require.Equal(t, len(seededTopicSections), m.SectionCount, "%s", raw)
		}
		require.Equal(t, len(ids), out.Total)
		return ids
	}

	mendoza := guardianSession(t)
	sofia := exchange(t, next.StudentEmail)
	mendozaMats := readMaterials(wardMaterialsPath+"?page=1&limit=20", mendoza.AccessToken)
	sofiaMats := readMaterials(myMaterialsPath, sofia.AccessToken)
	require.Equal(t, []string{next.MaterialFractionsID}, mendozaMats)
	require.Equal(t, sofiaMats, mendozaMats)
	require.NotContains(t, mendozaMats, next.MaterialUnassignedFractionsID)

	castro := exchange(t, next.GuardianCastroEmail)
	switchSchool := func(schoolID string) string {
		status, raw := roleflow.SwitchSubject(t, identity, castro.AccessToken, "ward:"+next.StudentCarlosUserID, schoolID, "")
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		return parseSession(t, raw).AccessToken
	}

	carlosIgnacio := switchSchool(next.SchoolSanIgnacioID)
	carlosAcademy := switchSchool(next.SchoolAcademyID)

	require.Equal(t, []string{next.MaterialFractionsID},
		readMaterials(wardMaterialsPath+"?page=1&limit=20", carlosIgnacio))
	require.Empty(t, readMaterials(wardMaterialsPath+"?page=1&limit=20", carlosAcademy))

	readAssessments := func(token string) []string {
		status, raw := call(t, learning(t), http.MethodGet, wardAssessmentsPath, token, nil)
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		var out assessmentList
		require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
		ids := make([]string, len(out.Assessments))
		for i, a := range out.Assessments {
			ids[i] = a.Assessment.ID
			requireUTC(t, a.AssignedAt)
			if a.DueDate != nil {
				requireUTC(t, *a.DueDate)
			}
		}
		require.Equal(t, len(ids), out.Total)
		return ids
	}

	ignacioAssess := readAssessments(carlosIgnacio)
	require.Equal(t, []string{
		next.AssessmentIntegersID,
		next.AssessmentReadingID,
		next.AssessmentClosedID,
		next.AssessmentTimedID,
		next.AssessmentFractionsID,
		next.AssessmentReviewID,
	}, ignacioAssess)
	require.Empty(t, readAssessments(carlosAcademy))
}

// requireUTC afirma que cada instante servido acaba en Z (P-08).
func requireUTC(t *testing.T, instants ...string) {
	t.Helper()
	for _, instant := range instants {
		require.Regexp(t, `^\d{4}-\d{2}-\d{2}T.*Z$`, instant)
	}
}
