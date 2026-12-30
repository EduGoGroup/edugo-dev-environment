//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

// Las rutas con las que el docente cambia sus evaluaciones (AR-06.7).
const (
	assessmentPath                 = "/api/v1/assessments/:id"
	assessmentArchivePath          = "/api/v1/assessments/:id/archive"
	assessmentPublishCatalogPath   = "/api/v1/assessments/:id/publish-catalog"
	assessmentUnpublishCatalogPath = "/api/v1/assessments/:id/unpublish-catalog"
	assessmentQuestionsPath        = "/api/v1/assessments/:id/questions"
	assessmentReorderPath          = "/api/v1/assessments/:id/questions/reorder"
	assessmentQuestionPath         = "/api/v1/assessments/:id/questions/:question_id"
	questionPrepFeedbackPath       = "/api/v1/questions/:question_id/prep-feedback"
)

var teacherAssessmentEditRoutes = []route{
	{apiLearning, http.MethodPost, assessmentsPath, next.PermAssessmentsCreate, http.StatusCreated, teacherOnly},
	{apiLearning, http.MethodPut, assessmentPath, next.PermAssessmentsUpdate, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodDelete, assessmentPath, next.PermAssessmentsDelete, http.StatusNoContent, teacherOnly},
	{apiLearning, http.MethodPost, assessmentArchivePath, next.PermAssessmentsUpdate, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPost, assessmentPublishCatalogPath, next.PermAssessmentsUpdate, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPost, assessmentUnpublishCatalogPath, next.PermAssessmentsUpdate, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPost, assessmentQuestionsPath, next.PermAssessmentsUpdate, http.StatusCreated, teacherOnly},
	{apiLearning, http.MethodPost, assessmentReorderPath, next.PermAssessmentsUpdate, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPost, questionPrepFeedbackPath, next.PermAssessmentsUpdate, http.StatusNoContent, teacherOnly},
	{apiLearning, http.MethodPut, assessmentQuestionPath, next.PermAssessmentsUpdate, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodDelete, assessmentQuestionPath, next.PermAssessmentsUpdate, http.StatusNoContent, teacherOnly},
}

var newQuestion = map[string]any{"question_text": "¿Cuánto es 2 + 2?", "question_type": "short_answer", "correct_answer": "4", "points": 1}

var newAssessment = map[string]any{"title": "next_line_routes nueva", "subject_id": next.SubjectMathID}

func createsAssessment(r route) bool { return r.Path == assessmentsPath && r.Method == http.MethodPost }

// ownAssessment crea, con la sesión real de la docente, una evaluación con una pregunta. Se
// borra al acabar: otras pruebas cuentan las sembradas.
func ownAssessment(t *testing.T, bearer string) (id, questionID string) {
	t.Helper()
	created := learningJSON(t, http.MethodPost, assessmentsPath, bearer,
		map[string]any{"title": "Propia", "subject_id": next.SubjectMathID}, http.StatusCreated)
	id, _ = created["id"].(string)
	t.Cleanup(func() {
		require.NoError(t, roleflow.Get().DB.Exec(`DELETE FROM assessment.assessment WHERE id = ?`, id).Error)
	})
	question := learningJSON(t, http.MethodPost, strings.Replace(assessmentQuestionsPath, ":id", id, 1), bearer, newQuestion, http.StatusCreated)
	questionID, _ = question["id"].(string)
	require.NotEmpty(t, questionID)
	return id, questionID
}

func learningJSON(t *testing.T, method, path, bearer string, body any, want int) map[string]any {
	t.Helper()
	status, raw := call(t, learning(t), method, path, bearer, body)
	require.Equalf(t, want, status, "%s %s: %s", method, path, raw)
	out := map[string]any{}
	if len(raw) > 0 {
		require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
	}
	return out
}

// assessmentEditPath pone una evaluación propia en la ruta, en el estado que pide: publicada
// para archivarla y para el catálogo. Publicarla no es todavía de la docente (AR-06.8), así
// que se hace en la base. Con la ruta de otra ficha, false.
func assessmentEditPath(t *testing.T, r route, teacherBearer string) (string, bool) {
	t.Helper()
	if createsAssessment(r) { // la que nace se borra: otras pruebas cuentan las sembradas
		t.Cleanup(func() {
			require.NoError(t, roleflow.Get().DB.Exec(`DELETE FROM assessment.assessment WHERE title = ?`, newAssessment["title"]).Error)
		})
		return r.Path, true
	}
	switch r.Path {
	case assessmentPath, assessmentQuestionsPath, assessmentQuestionPath, assessmentReorderPath, questionPrepFeedbackPath,
		assessmentArchivePath, assessmentPublishCatalogPath, assessmentUnpublishCatalogPath:
	default:
		return "", false
	}
	id, questionID := ownAssessment(t, teacherBearer)
	reorderedQuestionID = questionID
	switch r.Path {
	case assessmentArchivePath, assessmentPublishCatalogPath, assessmentUnpublishCatalogPath:
		require.NoError(t, roleflow.Get().DB.Exec(`UPDATE assessment.assessment SET status = 'published' WHERE id = ?`, id).Error)
	}
	return strings.NewReplacer(":id", id, ":question_id", questionID).Replace(r.Path), true
}

// reorderedQuestionID es la pregunta de la última ruta que se armó: ordenar la pide en el cuerpo.
var reorderedQuestionID string

func assessmentEditBody(r route) (any, bool) {
	if createsAssessment(r) {
		return newAssessment, true
	}
	switch r.Path {
	case assessmentQuestionsPath:
		return newQuestion, true
	case assessmentQuestionPath:
		return map[string]any{"question_text": "¿Cuánto es 3 + 3?", "correct_answer": "6"}, r.Method == http.MethodPut
	case assessmentReorderPath:
		return map[string]any{"ordered_ids": []string{reorderedQuestionID}}, true
	case questionPrepFeedbackPath:
		return map[string]any{"comment": "next_line_routes"}, true
	}
	return nil, false
}

// TestTeacherWritesHerAssessment: con su sesión real, prof.martinez crea, edita, vacía y
// borra. Sin nota de corte, nace con la de San Ignacio.
func TestTeacherWritesHerAssessment(t *testing.T) {
	bearer := teacherSession(t).AccessToken
	id, _ := ownAssessment(t, bearer)
	path := strings.Replace(assessmentPath, ":id", id, 1)

	got := learningJSON(t, http.MethodPut, path, bearer, map[string]any{"title": "Otro título", "description": "Con texto", "max_attempts": 2}, http.StatusOK)
	require.Equal(t, "Otro título", got["title"])
	require.EqualValues(t, 60, got["pass_threshold"], "la nota de San Ignacio")
	require.NotContains(t, got, "passing_score")

	got = learningJSON(t, http.MethodPut, path, bearer, map[string]any{"description": nil, "max_attempts": nil}, http.StatusOK)
	require.NotContains(t, got, "description")
	require.NotContains(t, got, "max_attempts")

	learningJSON(t, http.MethodDelete, path, bearer, nil, http.StatusNoContent)
	learningJSON(t, http.MethodGet, path, bearer, nil, http.StatusNotFound)

	// Con intentos no se borra: la de geometría, sembrada, los tiene.
	taken := learningJSON(t, http.MethodDelete, strings.Replace(assessmentPath, ":id", next.AssessmentReviewID, 1), bearer, nil, http.StatusConflict)
	require.Equal(t, "ASSESSMENT_HAS_ATTEMPTS", taken["code"])
}
