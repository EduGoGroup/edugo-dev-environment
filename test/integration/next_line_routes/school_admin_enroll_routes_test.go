//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/entities"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

const (
	offeringRosterPath = subjectOfferingByIDPath + "/enrollments"
	offeringEnrollPath = subjectOfferingByIDPath + "/enroll"
)

// enrollRoutes son las rutas de la inscripción (HU-04.6): solo el directivo ve
// el roster e inscribe. La lista de alumnos es `by-role`, que ya está en la tabla.
var enrollRoutes = []route{
	{apiAcademic, http.MethodGet, offeringRosterPath, next.PermMembershipsRead, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodPost, offeringEnrollPath, next.PermSubjectOfferingsEnroll, http.StatusOK, schoolAdminOnly},
}

func init() {
	bundleExpectations[next.ScreenOfferingRosterListKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "title", "page_title", "form", "parent_param", "api_prefix", "api_base_path",
			"pagination", "items_key", "total_key", "empty_state_title",
			"empty_state_description", "columns", "actions",
		},
		slotValues: map[string]string{
			"api_prefix":   `"academic"`,
			"form":         `"` + next.ScreenOfferingEnrollFormKey + `"`,
			"parent_param": `"offering_id"`,
			"pagination":   `"none"`,
			"items_key":    `"memberships"`,
			"total_key":    `"total"`,
		},
		apiBasePath:   next.OfferingEnrollmentsAPIPath,
		actionsPrefix: next.PermSubjectOfferingsEnroll,
	}
	bundleExpectations[next.ScreenOfferingEnrollFormKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "title", "page_title", "write_mode", "always_send", "api_prefix",
			"api_base_path", "item_path", "fields", "texts", "errors", "create_outcome", "actions",
		},
		slotValues: map[string]string{
			"api_prefix":  `"academic"`,
			"write_mode":  `"direct"`,
			"always_send": `[]`,
		},
		apiBasePath:   next.OfferingEnrollAPIPath,
		actionsPrefix: next.PermSubjectOfferingsEnroll,
	}
}

// enrollConcretePath usa la sesión sembrada para leer y una sesión nueva, de
// una materia nueva, para inscribir: así ningún alumno la cursa ya.
func enrollConcretePath(t *testing.T, r route) (string, bool) {
	t.Helper()
	switch r.Path {
	case offeringRosterPath:
		return strings.Replace(r.Path, ":id", next.OfferingMathID, 1), true
	case offeringEnrollPath:
		admin := schoolAdminSession(t).AccessToken
		return strings.Replace(r.Path, ":id", createZZOffering(t, admin, createZZSubject(t, admin)), 1), true
	default:
		return "", false
	}
}

func enrollBody(r route) (any, bool) {
	if r.API != apiAcademic || r.Path != offeringEnrollPath {
		return nil, false
	}
	return enrollRequest(next.MembershipFillerMateoID), true
}

func enrollRequest(student string) map[string]any {
	return map[string]any{"student_membership_ids": []string{student}}
}

// fifthAStudents son los cinco alumnos sembrados en 5to A.
var fifthAStudents = []string{
	next.MembershipStudentFifthAID, next.MembershipCarlosFifthAID, next.MembershipDiegoFifthAID,
	next.MembershipFillerMateoID, next.MembershipFillerValentinaID,
}

// memberIDs lee una lista de miembros y devuelve sus ids.
func memberIDs(t *testing.T, bearer, path string) []string {
	t.Helper()
	status, raw := call(t, academic(t), http.MethodGet, path, bearer, nil)
	require.Equalf(t, http.StatusOK, status, "GET %s: %s", path, raw)
	var out struct {
		Memberships []memberView `json:"memberships"`
		Total       int          `json:"total"`
	}
	require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
	require.Len(t, out.Memberships, out.Total)
	ids := make([]string, 0, out.Total)
	for _, m := range out.Memberships {
		ids = append(ids, m.ID)
	}
	return ids
}

// enrolledInDB es la `SELECT` de CA-04.E.escritura: quién cursa la sesión.
func enrolledInDB(t *testing.T, offering string) []string {
	t.Helper()
	ids := []string{}
	require.NoError(t, roleflow.Get().DB.Raw(
		`SELECT student_membership_id::text FROM academic.subject_offering_enrollments
		  WHERE offering_id = ? ORDER BY student_membership_id`, offering,
	).Scan(&ids).Error)
	return ids
}

type enrollResult struct {
	Enrolled []string `json:"enrolled"`
	Rejected []struct {
		StudentMembershipID string `json:"student_membership_id"`
		Reason              string `json:"reason"`
	} `json:"rejected"`
}

func enroll(t *testing.T, bearer, offering, student string) enrollResult {
	t.Helper()
	status, raw := call(t, academic(t), http.MethodPost, subjectOfferingsPath+"/"+offering+"/enroll",
		bearer, enrollRequest(student))
	require.Equalf(t, http.StatusOK, status, "inscribir: %s", raw)
	var out enrollResult
	require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
	// El cliente distingue «ya estaba» de «respuesta ilegible» por esto.
	require.NotNil(t, out.Enrolled, "enrolled viaja siempre como lista: %s", raw)
	require.NotNil(t, out.Rejected, "rejected viaja siempre como lista: %s", raw)
	return out
}

func requireEnrollRefused(t *testing.T, bearer, offering, student string, want int, code string) {
	t.Helper()
	before := enrolledInDB(t, offering)
	status, raw := call(t, academic(t), http.MethodPost, subjectOfferingsPath+"/"+offering+"/enroll",
		bearer, enrollRequest(student))
	require.Equalf(t, want, status, "%s", raw)
	var out struct {
		Code string `json:"code"`
	}
	require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
	require.Equal(t, code, out.Code)
	require.Equal(t, before, enrolledInDB(t, offering), "un rechazo no escribe")
}

// TestSchoolAdminEnrolls recorre la inscripción con la sesión del directivo, sin
// unidad en el token: el roster sembrado, los alumnos de un aula, inscribir (la
// fila queda), repetir (nada cambia) y cada rechazo, que no escribe
// (CA-04.E.escritura). Las sesiones son de la prueba y se borran por SQL, con
// sus inscripciones en cascada: no hay `DELETE` de una sesión.
func TestSchoolAdminEnrolls(t *testing.T) {
	bearer := schoolAdminSession(t).AccessToken

	require.ElementsMatch(t, fifthAStudents,
		memberIDs(t, bearer, subjectOfferingsPath+"/"+next.OfferingMathID+"/enrollments"))
	byRole := membershipsByRolePath + "?role_key=student&is_active=true&page=1&limit=100&academic_unit_id="
	require.ElementsMatch(t, fifthAStudents, memberIDs(t, bearer, byRole+next.UnitFifthAID))
	require.Empty(t, memberIDs(t, bearer, byRole+next.UnitSanIgnacioRootID))

	mateo := next.MembershipFillerMateoID
	offering := createZZOffering(t, bearer, createZZSubject(t, bearer))
	require.Empty(t, enrolledInDB(t, offering))
	require.Empty(t, memberIDs(t, bearer, subjectOfferingsPath+"/"+offering+"/enrollments"))

	first := enroll(t, bearer, offering, mateo)
	require.Equal(t, []string{mateo}, first.Enrolled)
	require.Empty(t, first.Rejected)
	require.Equal(t, []string{mateo}, enrolledInDB(t, offering))
	require.Equal(t, []string{mateo}, memberIDs(t, bearer, subjectOfferingsPath+"/"+offering+"/enrollments"))

	again := enroll(t, bearer, offering, mateo)
	require.Empty(t, again.Enrolled)
	require.Empty(t, again.Rejected)
	require.Equal(t, []string{mateo}, enrolledInDB(t, offering), "repetir no duplica")

	// Mateo ya cursa Matemática en 5to A en ese período: 200 con el rechazo dentro.
	otherMath := createZZOffering(t, bearer, next.SubjectMathID)
	declined := enroll(t, bearer, otherMath, mateo)
	require.Empty(t, declined.Enrolled)
	require.Len(t, declined.Rejected, 1)
	require.Equal(t, mateo, declined.Rejected[0].StudentMembershipID)
	require.Empty(t, enrolledInDB(t, otherMath))

	// Carlos por su membresía de la Academia: otra escuela.
	requireEnrollRefused(t, bearer, offering, next.MembershipCarlosClassMondayID,
		http.StatusBadRequest, "SUBJECT_OFFERING_INVALID_INPUT")

	// Sin docente, y después inactiva: en otra sesión, porque academic no deja
	// quitar el docente de una que ya tiene alumnos.
	empty := createZZOffering(t, bearer, createZZSubject(t, bearer))
	setOffering := func(body map[string]any) {
		t.Helper()
		status, raw := call(t, academic(t), http.MethodPut, subjectOfferingsPath+"/"+empty, bearer, body)
		require.Equalf(t, http.StatusOK, status, "PUT %v: %s", body, raw)
	}
	setOffering(map[string]any{"teacher_membership_id": nil})
	requireEnrollRefused(t, bearer, empty, next.MembershipDiegoFifthAID,
		http.StatusConflict, "OFFERING_HAS_NO_TEACHER")
	setOffering(map[string]any{"teacher_membership_id": next.MembershipTeacherFifthAID, "is_active": false})
	requireEnrollRefused(t, bearer, empty, next.MembershipDiegoFifthAID,
		http.StatusConflict, "OFFERING_INACTIVE")
}

// TestOnlyTheSchoolAdminEnrolls: el permiso no llega a los otros roles.
func TestOnlyTheSchoolAdminEnrolls(t *testing.T) {
	require.True(t, slices.Contains(schoolAdminSession(t).ActiveContext.Grants.Allow, next.PermSubjectOfferingsEnroll))
	for _, s := range []session{teacherSession(t), exchange(t, next.StudentEmail), guardianSession(t)} {
		require.NotContains(t, s.ActiveContext.Grants.Allow, next.PermSubjectOfferingsEnroll, s.ActiveContext.RoleName)
	}
}

// TestEnrollNeedsAUnitWithoutBrowseUnits: sin unidad en el token y sin
// `context.browse_units`, el roster y la inscripción responden 428 (ADR 0054).
func TestEnrollNeedsAUnitWithoutBrowseUnits(t *testing.T) {
	db := roleflow.Get().DB
	var grant entities.RoleGrant
	require.NoError(t, db.Where("role_id = ? AND pattern = ?", next.RoleSchoolAdminID, next.PermContextBrowseUnits).
		First(&grant).Error)
	require.NoError(t, db.Delete(&grant).Error)
	t.Cleanup(func() { require.NoError(t, db.Create(&grant).Error) })

	bearer := exchange(t, next.SchoolAdminEmail).AccessToken
	base := subjectOfferingsPath + "/" + next.OfferingMathID
	status, raw := call(t, academic(t), http.MethodGet, base+"/enrollments", bearer, nil)
	requireNoActiveUnit(t, "roster sin context.browse_units", status, raw)
	status, raw = call(t, academic(t), http.MethodPost, base+"/enroll", bearer, enrollRequest(next.MembershipFillerMateoID))
	requireNoActiveUnit(t, "inscribir sin context.browse_units", status, raw)
}
