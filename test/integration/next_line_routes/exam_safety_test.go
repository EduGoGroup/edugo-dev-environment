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

// AR-06.2 (CA-06.examen), con las sesiones reales de la línea nueva.

// forgetAttempt borra el intento al terminar: otras pruebas del paquete cuentan con
// que est.sofia no tenga ninguno de E-1.
func forgetAttempt(t *testing.T, attemptID string) {
	t.Cleanup(func() {
		db := roleflow.Get().DB
		require.NoError(t, db.Exec(`DELETE FROM academic.grade_item WHERE source_attempt_id = ?`, attemptID).Error)
		require.NoError(t, db.Exec(`DELETE FROM assessment.assessment_attempt WHERE id = ?`, attemptID).Error)
	})
}

// TestOpenExamHidesCorrectAnswers: est.sofia responde E-1 y pide su resultado sin
// entregar. Ve lo que respondió y ninguna correcta. Al entregar tampoco salen, porque
// puede repetirla.
func TestOpenExamHidesCorrectAnswers(t *testing.T) {
	sofia := exchange(t, next.StudentEmail).AccessToken
	attemptID := openAttempt(t, sofia)
	forgetAttempt(t, attemptID)
	at := func(path string) string { return strings.Replace(path, ":id", attemptID, 1) }

	answer := strings.Replace(at(attemptAnswerPath), ":question_index", "0", 1)
	status, raw := call(t, learning(t), http.MethodPut, answer, sofia, map[string]any{"answer": "1/4"})
	require.Equalf(t, http.StatusOK, status, "responder: %s", raw)

	status, raw = call(t, learning(t), http.MethodGet, at(attemptResultsPath), sofia, nil)
	require.Equalf(t, http.StatusOK, status, "resultado abierto: %s", raw)
	require.Contains(t, string(raw), `"student_answer":"1/4"`)
	require.NotContains(t, string(raw), `"correct_answer"`)

	status, raw = call(t, learning(t), http.MethodPost, at(attemptSubmitPath), sofia, nil)
	require.Equalf(t, http.StatusOK, status, "entregar: %s", raw)
	status, raw = call(t, learning(t), http.MethodGet, at(attemptResultsPath), sofia, nil)
	require.Equalf(t, http.StatusOK, status, "resultado entregado: %s", raw)
	require.NotContains(t, string(raw), `"correct_answer"`, "E-1 no tiene máximo: puede repetir (AR-06.9)")
}

// TestClosingWithPendingAnswersNeedsConfirmation: prof.martinez cierra un intento
// con respuestas sin corregir. Sin confirmar, 409 y sigue por revisar.
func TestClosingWithPendingAnswersNeedsConfirmation(t *testing.T) {
	teacher := teacherSession(t).AccessToken
	attemptID, _ := openPendingReviewAttempt(t, exchange(t, next.StudentEmail).AccessToken, teacher)
	forgetAttempt(t, attemptID)
	finalize := strings.Replace(attemptReviewFinalizePath, ":id", attemptID, 1)
	detail := strings.Replace(attemptReviewDetailPath, ":id", attemptID, 1)

	status, raw := call(t, learning(t), http.MethodPost, finalize, teacher, map[string]any{"teacher_feedback": "a medias"})
	require.Equalf(t, http.StatusConflict, status, "cerrar sin confirmar: %s", raw)
	require.Contains(t, string(raw), `"ATTEMPT_HAS_PENDING_ANSWERS"`)
	status, raw = call(t, learning(t), http.MethodGet, detail, teacher, nil)
	require.Equalf(t, http.StatusOK, status, "detalle tras el 409: %s", raw)
	require.Contains(t, string(raw), `"status":"pending_review"`)
	require.NotContains(t, string(raw), "a medias")

	status, raw = call(t, learning(t), http.MethodPost, finalize, teacher, map[string]any{"confirm_pending": true})
	require.Equalf(t, http.StatusOK, status, "cerrar confirmando: %s", raw)
	require.Contains(t, string(raw), `"status":"completed"`)
}
