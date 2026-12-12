//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

// openPendingReviewAttempt abre un intento de E-1 (sin máximo, con pregunta
// abierta) como la estudiante, lo entrega para que quede `pending_review` y
// devuelve su id y el id de su respuesta abierta (para probar los POST de
// calificación y cierre sin consumir los intentos sembrados de geometría).
func openPendingReviewAttempt(t *testing.T, studentBearer, teacherBearer string) (string, string) {
	t.Helper()
	attemptID := openAttempt(t, studentBearer)

	submitPath := strings.Replace(attemptSubmitPath, ":id", attemptID, 1)
	status, raw := call(t, learning(t), http.MethodPost, submitPath, studentBearer, nil)
	require.Equalf(t, http.StatusOK, status, "entregar intento de E-1: %s", raw)

	detailPath := strings.Replace(attemptReviewDetailPath, ":id", attemptID, 1)
	status, raw = call(t, learning(t), http.MethodGet, detailPath, teacherBearer, nil)
	require.Equalf(t, http.StatusOK, status, "leer detalle de revisión de E-1: %s", raw)

	var detail struct {
		Attempt struct {
			Status string `json:"status"`
		} `json:"attempt"`
		Answers []struct {
			ID           string `json:"id"`
			QuestionType string `json:"question_type"`
		} `json:"answers"`
	}
	require.NoError(t, json.Unmarshal(raw, &detail), "%s", raw)
	require.Equal(t, "pending_review", detail.Attempt.Status, "%s", raw)

	for _, ans := range detail.Answers {
		if ans.QuestionType == "open_ended" && ans.ID != "" {
			return attemptID, ans.ID
		}
	}
	t.Fatalf("intento %s de E-1 sin respuesta open_ended en %s", attemptID, raw)
	return "", ""
}

// TestSeededAttemptReviewDetailAndCancelledE4 afirma el detalle sembrado del
// intento `pending_review` de Mateo (HU-02.6, propuesta E4): 5 respuestas y la
// 5.ª (`open_ended`) con `review_status: "cancelled"` y `outcome: "cancelled"`.
func TestSeededAttemptReviewDetailAndCancelledE4(t *testing.T) {
	teacher := teacherSession(t)
	path := strings.Replace(attemptReviewDetailPath, ":id", next.AttemptReviewMateoID, 1)

	status, raw := call(t, learning(t), http.MethodGet, path, teacher.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)

	var detail struct {
		Attempt struct {
			ID       string   `json:"id"`
			Status   string   `json:"status"`
			Score    *float64 `json:"score"`
			MaxScore *float64 `json:"max_score"`
		} `json:"attempt"`
		Answers []struct {
			ID            string `json:"id"`
			QuestionIndex int    `json:"question_index"`
			QuestionType  string `json:"question_type"`
			ReviewStatus  string `json:"review_status"`
			Outcome       string `json:"outcome"`
		} `json:"answers"`
	}
	require.NoError(t, json.Unmarshal(raw, &detail), "%s", raw)
	require.Equal(t, next.AttemptReviewMateoID, detail.Attempt.ID)
	require.Equal(t, "pending_review", detail.Attempt.Status)
	require.Len(t, detail.Answers, 5, "%s", raw)

	var foundCancelled bool
	for _, ans := range detail.Answers {
		if ans.ID == next.AttemptAnswerMateoCancelledID {
			foundCancelled = true
			require.Equal(t, 4, ans.QuestionIndex)
			require.Equal(t, "open_ended", ans.QuestionType)
			require.Equal(t, "cancelled", ans.ReviewStatus)
			require.Equal(t, "cancelled", ans.Outcome)
		}
	}
	require.True(t, foundCancelled, "falta la respuesta anulada E4 en %s", raw)
}

// TestNonOwnerTeacherScope afirma el borde del ADR 0034 (propuesta 13,
// CA-02.6.titular): prof.gonzalez es docente activo en San Ignacio · 5.º A pero
// no es titular de OfferingMathID; su lista de evaluaciones y de intentos sale
// vacía (`200 []`), y el detalle, calificar y cerrar responden `404`.
func TestNonOwnerTeacherScope(t *testing.T) {
	nonOwner := exchange(t, next.NonOwnerTeacherEmail)
	require.NotNil(t, nonOwner.ActiveContext, "con una escuela y un aula el canje entra directo")
	require.Equal(t, next.RoleTeacher, nonOwner.ActiveContext.RoleName)
	require.Equal(t, next.SchoolSanIgnacioID, nonOwner.ActiveContext.SchoolID)
	require.Equal(t, next.UnitFifthAID, nonOwner.ActiveContext.AcademicUnitID)

	status, raw := call(t, learning(t), http.MethodGet, assessmentsPath+"?page=1&limit=20", nonOwner.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	var list struct {
		Assessments []any `json:"assessments"`
		Total       int   `json:"total"`
	}
	require.NoError(t, json.Unmarshal(raw, &list), "%s", raw)
	require.Empty(t, list.Assessments)
	require.Equal(t, 0, list.Total)

	attemptsPath := strings.Replace(assessmentAttemptsPath, ":id", next.AssessmentReviewID, 1)
	status, raw = call(t, learning(t), http.MethodGet, attemptsPath, nonOwner.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	require.JSONEq(t, `[]`, string(raw))

	detailPath := strings.Replace(attemptReviewDetailPath, ":id", next.AttemptReviewMateoID, 1)
	status, raw = call(t, learning(t), http.MethodGet, detailPath, nonOwner.AccessToken, nil)
	require.Equalf(t, http.StatusNotFound, status, "detalle docente ajeno: %s", raw)
	require.Contains(t, string(raw), "ATTEMPT_NOT_FOUND")

	gradePath := strings.Replace(
		strings.Replace(attemptReviewAnswerPath, ":id", next.AttemptReviewMateoID, 1),
		":answer_id", next.AttemptAnswerMateoCancelledID, 1,
	)
	status, raw = call(t, learning(t), http.MethodPost, gradePath, nonOwner.AccessToken,
		map[string]any{"points_awarded": 1.0, "feedback": "no titular"})
	require.Equalf(t, http.StatusNotFound, status, "calificar docente ajeno: %s", raw)
	require.Contains(t, string(raw), "ATTEMPT_NOT_FOUND")

	finalizePath := strings.Replace(attemptReviewFinalizePath, ":id", next.AttemptReviewMateoID, 1)
	status, raw = call(t, learning(t), http.MethodPost, finalizePath, nonOwner.AccessToken,
		map[string]any{"teacher_feedback": "no titular"})
	require.Equalf(t, http.StatusNotFound, status, "cerrar docente ajeno: %s", raw)
	require.Contains(t, string(raw), "ATTEMPT_NOT_FOUND")
}
