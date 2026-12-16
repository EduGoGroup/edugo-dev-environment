//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/entities"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

const (
	wardGradesPath     = "/api/v1/me/wards/grades"
	wardAttendancePath = "/api/v1/me/wards/attendance"
)

// wardRoutes son las dos rutas nuevas de academic en la AR-03.1: ningún rol de
// la línea lleva todavía su permiso, así que los tres con contexto completo
// deben recibir 403 INSUFFICIENT_PERMISSIONS (y nunca 428). La HU-03.3 las
// voltea a 200 para el representante.
var wardRoutes = []route{
	{apiAcademic, http.MethodGet, wardGradesPath, "academic.my_wards_grades.read:own", http.StatusOK, nil},
	{apiAcademic, http.MethodGet, wardAttendancePath, "academic.my_wards_attendance.read:own", http.StatusOK, nil},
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
		require.Equal(t, next.ScreenAnnouncementsListKey, s.ActiveContext.Landing)
		require.ElementsMatch(t, []string{next.PermAnnouncementsRead}, s.ActiveContext.Grants.Allow)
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

// TestGuardianAnnouncementsByWard afirma por id que el anuncio de 5to A
// (`a3…02`, destinatarios {student, guardian}) es visible para mendoza y para
// castro→Carlos en San Ignacio, y no para castro→Carlos en la Academia.
func TestGuardianAnnouncementsByWard(t *testing.T) {
	identity := roleflow.Get().Server

	hasMathAnnouncement := func(bearer string) bool {
		status, raw := roleflow.GetJSON(t, platform(t), announcementsPath+"?page=1&per_page=100", bearer)
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		var out struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
		for _, a := range out.Data {
			if a.ID == next.AnnouncementMathTestID {
				return true
			}
		}
		return false
	}

	mendoza := guardianSession(t)
	require.True(t, hasMathAnnouncement(mendoza.AccessToken),
		"mendoza debe ver el anuncio %s de 5to A", next.AnnouncementMathTestID)

	castro := exchange(t, next.GuardianCastroEmail)
	status, raw := roleflow.SwitchSubject(t, identity, castro.AccessToken,
		"ward:"+next.StudentCarlosUserID, next.SchoolSanIgnacioID, "")
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	require.True(t, hasMathAnnouncement(parseSession(t, raw).AccessToken),
		"castro->Carlos en San Ignacio debe ver %s", next.AnnouncementMathTestID)

	status, raw = roleflow.SwitchSubject(t, identity, castro.AccessToken,
		"ward:"+next.StudentCarlosUserID, next.SchoolAcademyID, "")
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	require.False(t, hasMathAnnouncement(parseSession(t, raw).AccessToken),
		"castro->Carlos en la Academia no debe ver %s", next.AnnouncementMathTestID)
}

// TestGuardianRouteBitesWithoutTheGrant es el caso rojo del tutor: sin su
// único grant (academic.announcements.read), GET /api/v1/announcements da 403.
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
