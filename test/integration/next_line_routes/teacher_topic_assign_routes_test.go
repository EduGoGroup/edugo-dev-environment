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

// Las rutas de las clases de un tema (AR-06.14): asignarlo, ver a cuáles va y quitarlo.
const topicAssignmentPath = "/api/v1/materials/:id/assignments/:assignment_id"

var teacherTopicAssignRoutes = []route{
	{apiLearning, http.MethodPost, topicAssignmentsPath, next.PermMaterialsAssign, http.StatusCreated, teacherOnly},
	{apiLearning, http.MethodGet, topicAssignmentsPath, next.PermMaterialsAssign, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodDelete, topicAssignmentPath, next.PermMaterialsAssign, http.StatusNoContent, teacherOnly},
}

// assignTopic asigna el tema a la clase de Matemáticas de 5to A y da el id de la asignación.
func assignTopic(t *testing.T, bearer, topicID string) string {
	t.Helper()
	got := learningJSON(t, http.MethodPost, strings.Replace(topicAssignmentsPath, ":id", topicID, 1), bearer, toOfferings(next.OfferingMathID), http.StatusCreated)
	return got["assignments"].([]any)[0].(map[string]any)["id"].(string)
}

// teacherTopicAssignPath pone en la ruta un tema propio, ya asignado para quitarlo. Con la ruta de otra
// ficha, false.
func teacherTopicAssignPath(t *testing.T, r route, bearer string) (string, bool) {
	t.Helper()
	switch r.Path {
	case topicAssignmentsPath:
		return strings.Replace(r.Path, ":id", ownTopic(t, bearer), 1), true
	case topicAssignmentPath:
		id := ownTopic(t, bearer)
		return strings.NewReplacer(":id", id, ":assignment_id", assignTopic(t, bearer, id)).Replace(r.Path), true
	}
	return "", false
}

// TestTeacherAssignsHerTopic: con su sesión real, prof.martinez asigna «Repaso de fracciones» a 5to A,
// lo ve en la lista y lo quita. La alumna y su representante lo ven mientras está, y ni ellas ni el
// directivo, con un aula elegida, pueden asignarlo. El tema queda como estaba: sin secciones.
func TestTeacherAssignsHerTopic(t *testing.T) {
	teacher, student, guardian := teacherSession(t).AccessToken, exchange(t, next.StudentEmail).AccessToken, guardianSession(t).AccessToken
	topic := topicsPath + "/" + next.MaterialUnassignedFractionsID
	path := topic + "/assignments"
	seen := func() []int {
		out := []int{}
		for _, r := range [][2]string{{strings.Replace(materialPath, ":id", next.MaterialUnassignedFractionsID, 1), student}, {"/api/v1/me/wards/materials/" + next.MaterialUnassignedFractionsID, guardian}} {
			status, _ := call(t, learning(t), http.MethodGet, r[0], r[1], nil)
			out = append(out, status)
		}
		return out
	}

	t.Cleanup(func() {
		db := roleflow.Get().DB
		require.NoError(t, db.Exec(`DELETE FROM content.material_assignment WHERE material_id = ?`, next.MaterialUnassignedFractionsID).Error)
		require.NoError(t, db.Exec(`DELETE FROM content.material_section WHERE material_id = ?`, next.MaterialUnassignedFractionsID).Error)
		require.NoError(t, db.Exec(`DELETE FROM notifications.notifications WHERE resource_id = ?`, next.MaterialUnassignedFractionsID).Error)
	})
	empty := learningJSON(t, http.MethodPost, path, teacher, toOfferings(next.OfferingMathID), http.StatusConflict)
	require.Equal(t, "MATERIAL_EMPTY", empty["code"])
	learningJSON(t, http.MethodPost, topic+"/sections", teacher, seededSections, http.StatusOK)

	mismatch := learningJSON(t, http.MethodPost, path, teacher, toOfferings(next.OfferingMathID, next.OfferingLanguageID), http.StatusBadRequest)
	require.Equal(t, []any{map[string]any{"field": "subject_offering_ids[1]", "rule": "subject_mismatch"}}, mismatch["fields"])
	require.Equal(t, []int{http.StatusNotFound, http.StatusNotFound}, seen(), "con una clase mala no se asigna a ninguna")

	id := assignTopic(t, teacher, next.MaterialUnassignedFractionsID)
	require.Equal(t, []int{http.StatusOK, http.StatusOK}, seen())
	list := learningJSON(t, http.MethodGet, path, teacher, nil, http.StatusOK)
	require.Equal(t, 1.0, list["total"])
	row := list["assignments"].([]any)[0].(map[string]any)
	require.Equal(t, []any{id, next.OfferingMathID, "Matemáticas", "5to A", 5.0, nil, nil},
		[]any{row["id"], row["subject_offering_id"], row["subject_name"], row["academic_unit_name"], row["student_count"], row["available_from"], row["available_until"]})

	for who, bearer := range map[string]string{"la alumna": student, "su representante": guardian, "el directivo": schoolAdminInFifthA(t).AccessToken} {
		for _, r := range teacherTopicAssignRoutes {
			var body any
			if r.Method == http.MethodPost {
				body = toOfferings(next.OfferingMathFifthBID)
			}
			status, raw := call(t, learning(t), r.Method, strings.NewReplacer(":id", next.MaterialUnassignedFractionsID, ":assignment_id", id).Replace(r.Path), bearer, body)
			requireDenied(t, who+" "+r.Method+" "+r.Path, status, raw)
		}
	}

	require.Equal(t, list, learningJSON(t, http.MethodGet, path, teacher, nil, http.StatusOK), "a quien se le niega no cambia nada")

	learningJSON(t, http.MethodDelete, path+"/"+id, teacher, nil, http.StatusNoContent)
	require.Equal(t, []int{http.StatusNotFound, http.StatusNotFound}, seen())
	learningJSON(t, http.MethodDelete, topic+"/sections/"+next.BookSectionFractionsID, teacher, nil, http.StatusNoContent)
}
