//go:build integration

package next_line_routes_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

func markedOption(text string, correct bool) map[string]any {
	return map[string]any{"option_text": text, "is_correct": correct}
}

// TestTeacherWritesHerQuestions (AR-06.7b): con su sesión real, prof.martinez le pone a su
// evaluación una pregunta de cada tipo, edita una y la borra. Las rutas ya están en la tabla
// (teacherAssessmentEditRoutes); aquí se mira además que el 403 del alumno no escriba nada.
func TestTeacherWritesHerQuestions(t *testing.T) {
	bearer := teacherSession(t).AccessToken
	id, _ := ownAssessment(t, bearer)
	path := strings.Replace(assessmentQuestionsPath, ":id", id, 1)

	var choicePath string
	for _, body := range []map[string]any{
		{"question_type": "multiple_choice", "options": []any{markedOption("3", false), markedOption("4", true)}},
		{"question_type": "multiple_select", "options": []any{markedOption("2", true), markedOption("4", true), markedOption("5", false)}},
		{"question_type": "true_false", "correct_answer": "true"},
		{"question_type": "short_answer", "correct_answer": "4"},
		{"question_type": "open_ended"},
	} {
		body["question_text"] = "¿Cuánto es 2 + 2?"
		created := learningJSON(t, http.MethodPost, path, bearer, body, http.StatusCreated)
		require.Equal(t, body["question_type"], created["question_type"])
		if body["question_type"] == "multiple_choice" {
			require.Equal(t, "4", created["correct_answer"], "sale de la opción marcada")
			choicePath = path + "/" + created["id"].(string)
		}
	}

	edited := learningJSON(t, http.MethodPut, choicePath, bearer,
		map[string]any{"options": []any{markedOption("cuatro", true), markedOption("cinco", false)}, "explanation": "Se cuentan"}, http.StatusOK)
	require.Equal(t, "cuatro", edited["correct_answer"])
	require.Equal(t, "Se cuentan", edited["explanation"])
	require.NotContains(t, learningJSON(t, http.MethodPut, choicePath, bearer, map[string]any{"explanation": nil}, http.StatusOK), "explanation")

	broken := learningJSON(t, http.MethodPut, choicePath, bearer,
		map[string]any{"options": []any{markedOption("cuatro", true), markedOption(" ", false)}}, http.StatusBadRequest)
	require.Equal(t, []any{map[string]any{"field": "options[1].option_text", "rule": "required"}}, broken["fields"])

	before := learningJSON(t, http.MethodGet, path, bearer, nil, http.StatusOK)
	require.EqualValues(t, 6, before["total"], "la de ownAssessment y las cinco")
	student := exchange(t, next.StudentEmail).AccessToken
	learningJSON(t, http.MethodPost, path, student, newQuestion, http.StatusForbidden)
	learningJSON(t, http.MethodPut, choicePath, student, map[string]any{"question_text": "Otra"}, http.StatusForbidden)
	learningJSON(t, http.MethodDelete, choicePath, student, nil, http.StatusForbidden)
	require.Equal(t, before, learningJSON(t, http.MethodGet, path, bearer, nil, http.StatusOK), "el alumno cambió algo")

	learningJSON(t, http.MethodDelete, choicePath, bearer, nil, http.StatusNoContent)
	require.EqualValues(t, 5, learningJSON(t, http.MethodGet, path, bearer, nil, http.StatusOK)["total"])
}
