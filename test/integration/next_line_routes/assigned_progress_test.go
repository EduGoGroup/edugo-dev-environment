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

// AR-06.9: est.sofia y su representante ven el estado y la nota de cada evaluación, y las
// correctas solo salen de las que ya no puede repetir.

// assignedProgress es lo que la fila dice de lo que lleva hecho el alumno.
type assignedProgress struct {
	Status            string   `json:"status"`
	AttemptsUsed      int      `json:"attempts_used"`
	RemainingAttempts *int     `json:"remaining_attempts"`
	AttemptID         *string  `json:"attempt_id"`
	SubmittedAt       *string  `json:"submitted_at"`
	Percentage        *float64 `json:"percentage"`
	Passed            *bool    `json:"passed"`
	IsLate            bool     `json:"is_late"`
}

func assignedRows(t *testing.T, path, bearer string) map[string]assignedProgress {
	t.Helper()
	status, raw := call(t, learning(t), http.MethodGet, path, bearer, nil)
	require.Equalf(t, http.StatusOK, status, "%s: %s", path, raw)
	t.Logf("GET %s: %s", path, raw)
	var list struct {
		Assessments []struct {
			Assessment struct {
				ID string `json:"id"`
			} `json:"assessment"`
			assignedProgress
		} `json:"assessments"`
	}
	require.NoError(t, json.Unmarshal(raw, &list))
	rows := map[string]assignedProgress{}
	for _, row := range list.Assessments {
		rows[row.Assessment.ID] = row.assignedProgress
	}
	return rows
}

func TestAssignedProgressForStudentAndGuardian(t *testing.T) {
	rows := assignedRows(t, assignedAssessmentsPath, exchange(t, next.StudentEmail).AccessToken)
	for name, c := range map[string]struct {
		id         string
		percentage float64
		passed     bool
	}{
		"Comprensión lectora": {next.AssessmentReadingID, 71.43, true},
		"Repaso de enteros":   {next.AssessmentIntegersID, 33.33, false},
	} {
		row := rows[c.id]
		require.Equal(t, "graded", row.Status, name)
		require.Equal(t, 1, row.AttemptsUsed, name)
		require.NotNil(t, row.AttemptID, name)
		require.NotNil(t, row.SubmittedAt, name)
		require.NotNil(t, row.Percentage, name)
		require.InDelta(t, c.percentage, *row.Percentage, 0.001, name)
		require.NotNil(t, row.Passed, name)
		require.Equal(t, c.passed, *row.Passed, name)
	}
	require.Equal(t, assignedProgress{Status: "not_started", IsLate: true}, rows[next.AssessmentClosedID], "vencida sin entregar")

	require.Equal(t, rows, assignedRows(t, wardAssessmentsPath, guardianSession(t).AccessToken), "el representante ve lo mismo")
}

func TestCorrectAnswersOnlyWithoutRetries(t *testing.T) {
	sofia := exchange(t, next.StudentEmail).AccessToken
	guardian := guardianSession(t).AccessToken
	attemptID := openAttempt(t, sofia)
	forgetAttempt(t, attemptID)
	status, sent := call(t, learning(t), http.MethodPost, strings.Replace(attemptSubmitPath, ":id", attemptID, 1), sofia, nil)
	require.Equalf(t, http.StatusOK, status, "entregar: %s", sent)
	require.Contains(t, string(sent), `"question_index"`, "el desglose sí viaja")
	require.NotContains(t, string(sent), `"correct_answer"`)
	t.Logf("POST %s: %s", attemptSubmitPath, sent)

	for name, c := range map[string]struct {
		assessmentID string
		want         bool
	}{
		"Prueba de fracciones, sin máximo": {next.AssessmentFractionsID, false},
		"Comprensión lectora, aprobada":    {next.AssessmentReadingID, true},
		"Repaso de enteros, sin intentos":  {next.AssessmentIntegersID, true},
	} {
		mine := assignedRows(t, assignedAssessmentsPath, sofia)[c.assessmentID].AttemptID
		require.NotNil(t, mine, name)
		for path, bearer := range map[string]string{
			strings.Replace(attemptResultsPath, ":id", *mine, 1):                           sofia,
			strings.Replace(wardAssessmentResultPath, ":assessment_id", c.assessmentID, 1): guardian,
		} {
			status, raw := call(t, learning(t), http.MethodGet, path, bearer, nil)
			require.Equalf(t, http.StatusOK, status, "%s: %s", name, raw)
			require.Equalf(t, c.want, strings.Contains(string(raw), `"correct_answer"`), "%s, %s: %s", name, path, raw)
		}
	}
}
