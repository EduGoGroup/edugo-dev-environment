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

// TestGuardianDashboardStatsRequiresBothOwnPermissions afirma que
// GET /api/v1/guardians/me/stats exige ambos permisos `:own` (RequireAllPermissions):
// quitar uno solo deja la ruta en 403 INSUFFICIENT_PERMISSIONS.
func TestGuardianDashboardStatsRequiresBothOwnPermissions(t *testing.T) {
	db := roleflow.Get().DB
	for _, perm := range []string{
		next.PermMyWardsGradesReadOwn,
		next.PermMyWardsAttendanceReadOwn,
	} {
		t.Run("sin "+perm, func(t *testing.T) {
			var grant entities.RoleGrant
			require.NoError(t, db.Where("role_id = ? AND pattern = ?", next.RoleGuardianID, perm).First(&grant).Error)
			require.NoError(t, db.Delete(&grant).Error)
			t.Cleanup(func() { require.NoError(t, db.Create(&grant).Error) })

			guardian := guardianSession(t)
			require.NotContains(t, guardian.ActiveContext.Grants.Allow, perm)

			status, raw := call(t, academic(t), http.MethodGet, guardianStatsPath, guardian.AccessToken, nil)
			requireDenied(t, "stats sin "+perm, status, raw)
			t.Logf("rojo, como debe: status=%d body=%s", status, raw)
		})
	}
}

// TestGuardianDashboardSummaryMatchesSeedSelection verifica el CA-03.3.seleccion del
// resumen: cada contexto devuelve las mismas cifras que una SELECT directa por
// membresía en la BD, y Carlos enseña un resumen distinto por escuela.
func TestGuardianDashboardSummaryMatchesSeedSelection(t *testing.T) {
	db := roleflow.Get().DB
	identity := roleflow.Get().Server
	castro := exchange(t, next.GuardianCastroEmail)

	switchCastro := func(studentID, schoolID string) string {
		status, raw := roleflow.SwitchSubject(t, identity, castro.AccessToken, "ward:"+studentID, schoolID, "")
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		return parseSession(t, raw).AccessToken
	}

	type selectRow struct {
		TotalSubjects   int     `gorm:"column:total_subjects"`
		AvgGrade        float64 `gorm:"column:avg_grade"`
		GradesCount     int     `gorm:"column:grades_count"`
		AttendanceRate  float64 `gorm:"column:attendance_rate"`
		AttendanceCount int     `gorm:"column:attendance_count"`
	}
	queryByMembership := func(studentID, schoolID, unitID string) selectRow {
		var row selectRow
		err := db.Raw(`SELECT
			COALESCE((SELECT COUNT(DISTINCT o.subject_id) FROM academic.subject_offering_enrollments e JOIN academic.subject_offerings o ON o.id = e.offering_id JOIN academic.memberships m ON m.id = e.student_membership_id WHERE m.user_id::text = ? AND m.school_id::text = ? AND m.academic_unit_id::text = ? AND m.status = 'active'), 0) as total_subjects,
			COALESCE((SELECT ROUND(AVG(g.grade_value), 2) FROM academic.grades g JOIN academic.memberships m ON m.id = g.membership_id WHERE m.user_id::text = ? AND m.school_id::text = ? AND m.academic_unit_id::text = ? AND m.status = 'active' AND g.grade_value IS NOT NULL), 0) as avg_grade,
			COALESCE((SELECT COUNT(g.grade_value) FROM academic.grades g JOIN academic.memberships m ON m.id = g.membership_id WHERE m.user_id::text = ? AND m.school_id::text = ? AND m.academic_unit_id::text = ? AND m.status = 'active' AND g.grade_value IS NOT NULL), 0) as grades_count,
			COALESCE((SELECT AVG(CASE WHEN a.status IN ('present', 'late', 'remote') THEN 1.0 ELSE 0.0 END) FROM academic.attendance a JOIN academic.memberships m ON m.id = a.membership_id WHERE m.user_id::text = ? AND m.school_id::text = ? AND m.academic_unit_id::text = ? AND m.status = 'active'), 0) as attendance_rate,
			COALESCE((SELECT COUNT(*) FROM academic.attendance a JOIN academic.memberships m ON m.id = a.membership_id WHERE m.user_id::text = ? AND m.school_id::text = ? AND m.academic_unit_id::text = ? AND m.status = 'active'), 0) as attendance_count`,
			studentID, schoolID, unitID,
			studentID, schoolID, unitID,
			studentID, schoolID, unitID,
			studentID, schoolID, unitID,
			studentID, schoolID, unitID,
		).Scan(&row).Error
		require.NoError(t, err)
		return row
	}

	type statsResp struct {
		ChildrenCount   int     `json:"children_count"`
		TotalSubjects   int     `json:"total_subjects"`
		AvgScore        float64 `json:"avg_score"`
		AvgGrade        float64 `json:"avg_grade"`
		GradesCount     int     `json:"grades_count"`
		AttendanceRate  float64 `json:"attendance_rate"`
		AttendanceCount int     `json:"attendance_count"`
	}

	cases := []struct {
		name      string
		token     string
		studentID string
		schoolID  string
		unitID    string
	}{
		{"Sofia San Ignacio", guardianSession(t).AccessToken, next.StudentUserID, next.SchoolSanIgnacioID, next.UnitFifthAID},
		{"Carlos San Ignacio", switchCastro(next.StudentCarlosUserID, next.SchoolSanIgnacioID), next.StudentCarlosUserID, next.SchoolSanIgnacioID, next.UnitFifthAID},
		{"Carlos Academia", switchCastro(next.StudentCarlosUserID, next.SchoolAcademyID), next.StudentCarlosUserID, next.SchoolAcademyID, next.UnitClassMondayID},
		{"Diego San Ignacio", switchCastro(next.StudentDiegoUserID, next.SchoolSanIgnacioID), next.StudentDiegoUserID, next.SchoolSanIgnacioID, next.UnitFifthAID},
	}

	var results [4]statsResp
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := queryByMembership(tc.studentID, tc.schoolID, tc.unitID)
			status, raw := call(t, academic(t), http.MethodGet, guardianStatsPath, tc.token, nil)
			require.Equalf(t, http.StatusOK, status, "%s", raw)

			var got statsResp
			require.NoError(t, json.Unmarshal(raw, &got), "%s", raw)
			require.Equal(t, 1, got.ChildrenCount)
			require.Equal(t, want.TotalSubjects, got.TotalSubjects)
			require.InDelta(t, want.AvgGrade, got.AvgGrade, 0.0001)
			require.Equal(t, want.GradesCount, got.GradesCount)
			require.InDelta(t, want.AttendanceRate, got.AttendanceRate, 0.0001)
			require.Equal(t, want.AttendanceCount, got.AttendanceCount)
			t.Logf("%s stats=%s select=%+v", tc.name, raw, want)
			results[i] = got
		})
	}

	// Carlos en San Ignacio vs Academia: cifras distintas y exactas del seed.
	require.InDelta(t, 6.5, results[1].AvgGrade, 0.0001)
	require.Equal(t, 1, results[1].GradesCount)
	require.InDelta(t, 1.0, results[1].AttendanceRate, 0.0001)
	require.Equal(t, 3, results[1].AttendanceCount)
	require.Equal(t, 1, results[1].TotalSubjects)

	require.InDelta(t, 5.2, results[2].AvgGrade, 0.0001)
	require.Equal(t, 1, results[2].GradesCount)
	require.InDelta(t, 0.5, results[2].AttendanceRate, 0.0001)
	require.Equal(t, 2, results[2].AttendanceCount)
	require.Equal(t, 1, results[2].TotalSubjects)
}
