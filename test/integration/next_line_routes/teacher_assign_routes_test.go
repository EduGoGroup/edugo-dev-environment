//go:build integration

package next_line_routes_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

// Las rutas con las que el docente publica su evaluación y la asigna a sus clases (AR-06.8).
const (
	assessmentPublishPath     = "/api/v1/assessments/:id/publish"
	assessmentAssignmentsPath = "/api/v1/assessments/:id/assignments"
	assessmentAssignmentPath  = "/api/v1/assessments/:id/assignments/:assignment_id"
)

var teacherAssignRoutes = []route{
	{apiLearning, http.MethodPost, assessmentPublishPath, next.PermAssessmentsPublish, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPost, assessmentAssignmentsPath, next.PermAssessmentsAssign, http.StatusCreated, teacherOnly},
	{apiLearning, http.MethodGet, assessmentAssignmentsPath, next.PermAssessmentsAssign, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPatch, assessmentAssignmentPath, next.PermAssessmentsAssign, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodDelete, assessmentAssignmentPath, next.PermAssessmentsAssign, http.StatusNoContent, teacherOnly},
}

// ownPublished crea y publica una evaluación con la sesión real de la docente. Se borra al
// acabar, con lo que cuelga de ella y sus avisos.
func ownPublished(t *testing.T, bearer string) string {
	t.Helper()
	id, _ := ownAssessment(t, bearer)
	learningJSON(t, http.MethodPost, strings.Replace(assessmentPublishPath, ":id", id, 1), bearer, nil, http.StatusOK)
	t.Cleanup(func() {
		require.NoError(t, roleflow.Get().DB.Exec(`DELETE FROM notifications.notifications WHERE resource_id = ?`, id).Error)
	})
	return id
}

func toOfferings(ids ...string) map[string]any { return map[string]any{"subject_offering_ids": ids} }

// assignTo asigna la evaluación y da el id de cada asignación nueva, por su clase.
func assignTo(t *testing.T, bearer, assessmentID string, offerings ...string) map[string]string {
	t.Helper()
	got := learningJSON(t, http.MethodPost, strings.Replace(assessmentAssignmentsPath, ":id", assessmentID, 1), bearer,
		toOfferings(offerings...), http.StatusCreated)
	ids := map[string]string{}
	for _, item := range got["assignments"].([]any) {
		row := item.(map[string]any)
		ids[row["subject_offering_id"].(string)] = row["id"].(string)
	}
	return ids
}

// teacherAssignPath pone en la ruta una evaluación propia en el estado que pide: en borrador
// para publicarla, publicada para asignarla y ya asignada para cambiarla o quitarla. Con la
// ruta de otra ficha, false.
func teacherAssignPath(t *testing.T, r route, teacherBearer string) (string, bool) {
	t.Helper()
	switch r.Path {
	case assessmentPublishPath:
		id, _ := ownAssessment(t, teacherBearer)
		return strings.Replace(r.Path, ":id", id, 1), true
	case assessmentAssignmentsPath:
		return strings.Replace(r.Path, ":id", ownPublished(t, teacherBearer), 1), true
	case assessmentAssignmentPath:
		id := ownPublished(t, teacherBearer)
		assignmentID := assignTo(t, teacherBearer, id, next.OfferingMathID)[next.OfferingMathID]
		return strings.NewReplacer(":id", id, ":assignment_id", assignmentID).Replace(r.Path), true
	}
	return "", false
}

func teacherAssignBody(r route) (any, bool) {
	switch {
	case r.Path == assessmentAssignmentsPath && r.Method == http.MethodPost:
		return toOfferings(next.OfferingMathID, next.OfferingMathFifthBID), true
	case r.Path == assessmentAssignmentPath && r.Method == http.MethodPatch:
		return map[string]any{"due_date": "2099-03-15T23:00:00Z"}, true
	case r.Path == assessmentPublishPath:
		return nil, true
	}
	return nil, false
}

// seesAssigned dice si la evaluación está en «Mis evaluaciones» de esa sesión.
func seesAssigned(t *testing.T, bearer, assessmentID string) bool {
	t.Helper()
	status, raw := call(t, learning(t), http.MethodGet, assignedAssessmentsPath, bearer, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	return strings.Contains(string(raw), assessmentID)
}

// TestTeacherAssignsToHerClasses: con las sesiones reales, prof.martinez publica una
// evaluación y la asigna a 5to A y 5to B de una vez. Las alumnas de las dos la ven, y se quita
// de una clase solo si nadie ha empezado.
func TestTeacherAssignsToHerClasses(t *testing.T) {
	teacher := teacherSession(t).AccessToken
	sofia := exchange(t, next.StudentEmail).AccessToken
	emiliaSession := exchange(t, next.StudentEmiliaEmail)
	require.NotNil(t, emiliaSession.ActiveContext, "con una escuela y un aula entra directo")
	require.Equal(t, next.UnitFifthBID, emiliaSession.ActiveContext.AcademicUnitID)
	emilia := emiliaSession.AccessToken

	id := ownPublished(t, teacher)
	path := strings.Replace(assessmentAssignmentsPath, ":id", id, 1)
	mismatch := learningJSON(t, http.MethodPost, path, teacher, toOfferings(next.OfferingMathID, next.OfferingLanguageID), http.StatusBadRequest)
	require.Equal(t, []any{map[string]any{"field": "subject_offering_ids[1]", "rule": "subject_mismatch"}}, mismatch["fields"])
	require.False(t, seesAssigned(t, sofia, id), "con una clase mala no se asigna a ninguna")

	assigned := assignTo(t, teacher, id, next.OfferingMathID, next.OfferingMathFifthBID)
	require.Len(t, assigned, 2)
	require.True(t, seesAssigned(t, sofia, id))
	require.True(t, seesAssigned(t, emilia, id))

	start := strings.Replace(assessmentStartPath, ":id", id, 1)
	learningJSON(t, http.MethodPost, start, sofia, nil, http.StatusCreated)
	var rows []string
	for _, item := range learningJSON(t, http.MethodGet, path, teacher, nil, http.StatusOK)["assignments"].([]any) {
		row := item.(map[string]any)
		rows = append(rows, row["academic_unit_name"].(string)+" · "+row["subject_name"].(string))
		require.Equal(t, row["academic_unit_name"] == "5to A", row["has_attempts"])
		want := map[any]float64{"5to A": 5, "5to B": 1}[row["academic_unit_name"]]
		require.Equal(t, want, row["student_count"])
	}
	require.Equal(t, []string{"5to A · Matemáticas", "5to B · Matemáticas"}, rows)

	taken := learningJSON(t, http.MethodDelete, path+"/"+assigned[next.OfferingMathID], teacher, nil, http.StatusConflict)
	require.Equal(t, "ASSIGNMENT_HAS_ATTEMPTS", taken["code"])
	learningJSON(t, http.MethodDelete, path+"/"+assigned[next.OfferingMathFifthBID], teacher, nil, http.StatusNoContent)
	require.True(t, seesAssigned(t, sofia, id))
	require.False(t, seesAssigned(t, emilia, id))

	// De vuelta en 5to B: la docente, que entra por 5to A, ve los intentos de las dos clases.
	assignTo(t, teacher, id, next.OfferingMathID, next.OfferingMathFifthBID)
	learningJSON(t, http.MethodPost, start, emilia, nil, http.StatusCreated)
	status, raw := call(t, learning(t), http.MethodGet, strings.Replace(assessmentAttemptsPath, ":id", id, 1), teacher, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	require.Contains(t, string(raw), "Sofia")
	require.Contains(t, string(raw), "Emilia")
}
