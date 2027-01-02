//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

// AR-06.16: la corrección con IA, a la vista, con las sesiones reales de la línea
// nueva. Ninguna prueba afirma lo que escribe un modelo (ADR 0048): aquí solo hay
// estado y respuestas HTTP. La suite arranca learning sin Rabbit, así que pedir la
// corrección no publica nada.
//
// Las dos rutas no siembran permiso (usan `content.assessments.review` y
// `content.assessments.read`), por eso no van en routeTable.
const (
	attemptAIReviewPath = "/api/v1/attempts/:id/ai-review"
	aiCapabilitiesPath  = "/api/v1/me/ai-capabilities"
)

// aiReviewDetail es lo que estas pruebas leen de la revisión de un intento. Las
// respuestas van como mapas para distinguir una clave ausente de una vacía.
type aiReviewDetail struct {
	Attempt map[string]json.RawMessage   `json:"attempt"`
	Answers []map[string]json.RawMessage `json:"answers"`
}

func readAIReviewDetail(t *testing.T, attemptID, bearer string) aiReviewDetail {
	t.Helper()
	path := strings.Replace(attemptReviewDetailPath, ":id", attemptID, 1)
	status, raw := call(t, learning(t), http.MethodGet, path, bearer, nil)
	require.Equalf(t, http.StatusOK, status, "revisión de %s: %s", attemptID, raw)
	var detail aiReviewDetail
	require.NoError(t, json.Unmarshal(raw, &detail), "%s", raw)
	require.Containsf(t, detail.Attempt, "ai_review", "attempt.ai_review va siempre: %s", raw)
	return detail
}

// forgetAIReviewRequest borra al terminar la fila de `assessment.ai_failure` que deja
// pedir la corrección: el resto del paquete cuenta con el intento tal como se sembró.
// El motivo de las respuestas no hay que reponerlo: la semilla no siembra ninguno. Lo
// único que queda distinto es el `updated_at` de sus dos respuestas pendientes.
func forgetAIReviewRequest(t *testing.T, attemptID string) {
	t.Cleanup(func() {
		require.NoError(t, roleflow.Get().DB.Exec(
			`DELETE FROM assessment.ai_failure WHERE target_type = 'attempt' AND target_id = ?`, attemptID).Error)
	})
}

// TestTeacherReadsAndRequestsAIReview: prof.martinez lee la revisión del intento de
// Valentina (por revisar, con dos abiertas pendientes) con las claves nuevas, pide la
// corrección a la IA dos veces y la revisión pasa a decir que está pedida.
func TestTeacherReadsAndRequestsAIReview(t *testing.T) {
	teacher := teacherSession(t).AccessToken
	attemptID := next.AttemptReviewValentinaID

	detail := readAIReviewDetail(t, attemptID, teacher)
	require.JSONEq(t, `"pending_review"`, string(detail.Attempt["status"]))
	require.JSONEq(t, `{"status":"available","can_request":true}`, string(detail.Attempt["ai_review"]),
		"la escuela corrige con IA, quedan pendientes y nadie la ha pedido")
	require.Len(t, detail.Answers, 5)

	options := map[string]string{"0": `["5","6","8"]`, "1": `["8 cm","12 cm","16 cm"]`}
	pending, withOptions := 0, 0
	for _, answer := range detail.Answers {
		index := string(answer["question_index"])
		if want, ok := options[index]; ok {
			require.JSONEqf(t, want, string(answer["options"]), "opciones de la pregunta %s", index)
			withOptions++
		} else {
			require.NotContainsf(t, answer, "options", "la pregunta %s no tiene opciones", index)
		}
		// La semilla no pone `explanation` en ninguna pregunta ni motivo en ninguna respuesta: las dos
		// claves no viajan. Que viajan cuando los hay lo prueba la integración de learning.
		require.NotContainsf(t, answer, "rubric", "pregunta %s", index)
		require.NotContainsf(t, answer, "ai_review_reason", "pregunta %s", index)

		questionType := string(answer["question_type"])
		if string(answer["review_status"]) == `"pending"` && (questionType == `"open_ended"` || questionType == `"short_answer"`) {
			pending++
		}
	}
	require.Equal(t, 2, pending, "las dos abiertas pendientes del intento sembrado")
	require.Equal(t, len(options), withOptions, "las dos preguntas con opciones se compararon")

	forgetAIReviewRequest(t, attemptID)
	path := strings.Replace(attemptAIReviewPath, ":id", attemptID, 1)
	requested := fmt.Sprintf(`{"attempt_id":%q,"status":"requested","pending_answers":%d}`, attemptID, pending)
	for _, label := range []string{"pedir la corrección", "pedirla otra vez"} {
		status, raw := call(t, learning(t), http.MethodPost, path, teacher, nil)
		require.Equalf(t, http.StatusAccepted, status, "%s: %s", label, raw)
		require.JSONEqf(t, requested, string(raw), label)
	}

	detail = readAIReviewDetail(t, attemptID, teacher)
	require.JSONEq(t, `{"status":"requested","can_request":false}`, string(detail.Attempt["ai_review"]))
}

// TestTeacherReadsAICapabilities: en San Ignacio la IA genera y corrige.
func TestTeacherReadsAICapabilities(t *testing.T) {
	status, raw := call(t, learning(t), http.MethodGet, aiCapabilitiesPath, teacherSession(t).AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	require.JSONEq(t, `{"can_generate": true, "can_review": true}`, string(raw))
}

// TestStudentIsDeniedTheAIRoutes: est.sofia no puede pedir la corrección ni leer lo
// que la IA hace en su escuela.
func TestStudentIsDeniedTheAIRoutes(t *testing.T) {
	student := exchange(t, next.StudentEmail).AccessToken

	path := strings.Replace(attemptAIReviewPath, ":id", next.AttemptReviewValentinaID, 1)
	status, raw := call(t, learning(t), http.MethodPost, path, student, nil)
	requireDenied(t, "la estudiante pide la corrección", status, raw)

	status, raw = call(t, learning(t), http.MethodGet, aiCapabilitiesPath, student, nil)
	requireDenied(t, "la estudiante lee las capacidades de IA", status, raw)
}

// TestTeacherBundleCarriesTheAIReviewAction: el bundle de la docente trae, en la revisión de un
// intento, la acción de pedir la corrección con su permiso ya resuelto. La pantalla depende de ella.
func TestTeacherBundleCarriesTheAIReviewAction(t *testing.T) {
	screen := fetchBundle(t, teacherSession(t)).Screens[next.ScreenAttemptReviewDetailKey]
	var actions []map[string]any
	require.NoError(t, json.Unmarshal(screen.SlotData["actions"], &actions), "%s", screen.SlotData["actions"])
	for _, action := range actions {
		if action["id"] == "request-ai-review" {
			require.Equal(t, "Pedir corrección a la IA", action["label"])
			require.Equal(t, next.PermAssessmentsReview, action["permission"])
			return
		}
	}
	require.Failf(t, "falta la acción request-ai-review", "%s", screen.SlotData["actions"])
}
