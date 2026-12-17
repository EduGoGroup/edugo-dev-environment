//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/EduGoGroup/edugo-infrastructure/postgres/entities"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
	"github.com/EduGoGroup/edugo-shared/common/types/enum"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
)

// TestGuardianWardMaterialDownloadAndResult cubre las rutas R1, R2 y R3 de la
// HU-03.6 contra learning + identity reales, incluidos los negativos y el
// cierre del bug 0181 para el representante.
func TestGuardianWardMaterialDownloadAndResult(t *testing.T) {
	identity := roleflow.Get().Server
	sofiaToken := guardianSession(t).AccessToken
	castro := exchange(t, next.GuardianCastroEmail)

	switchCastro := func(studentID, schoolID string) string {
		status, raw := roleflow.SwitchSubject(t, identity, castro.AccessToken, "ward:"+studentID, schoolID, "")
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		return parseSession(t, raw).AccessToken
	}

	diegoToken := switchCastro(next.StudentDiegoUserID, next.SchoolSanIgnacioID)
	carlosAcademyToken := switchCastro(next.StudentCarlosUserID, next.SchoolAcademyID)

	// R1 y R2 (200 con firma S3 real) para Sofía y Diego (ambos en 5to A, San Ignacio).
	for _, tc := range []struct {
		name, token string
	}{
		{"Sofia", sofiaToken},
		{"Diego", diegoToken},
	} {
		t.Run("R1_R2_200_"+tc.name, func(t *testing.T) {
			st1, raw1 := call(t, learning(t), http.MethodGet, "/api/v1/me/wards/materials/"+next.MaterialFractionsID, tc.token, nil)
			require.Equalf(t, http.StatusOK, st1, "%s", raw1)
			var mat struct {
				ID    string   `json:"id"`
				Tags  []string `json:"tags"`
				Files []struct {
					ID string `json:"id"`
				} `json:"files"`
			}
			require.NoError(t, json.Unmarshal(raw1, &mat))
			require.Equal(t, next.MaterialFractionsID, mat.ID)
			require.Empty(t, mat.Tags)
			require.Len(t, mat.Files, 1)

			st2, raw2 := call(t, learning(t), http.MethodGet,
				"/api/v1/me/wards/materials/"+next.MaterialFractionsID+"/files/"+next.MaterialFractionsFileID+"/download-url?disposition=inline",
				tc.token, nil)
			require.Equalf(t, http.StatusOK, st2, "%s", raw2)
			var dl struct {
				URL       string `json:"url"`
				ExpiresAt string `json:"expires_at"`
			}
			require.NoError(t, json.Unmarshal(raw2, &dl))
			require.Contains(t, dl.URL, "X-Amz-Signature=")
			require.NotEmpty(t, dl.ExpiresAt)
		})
	}

	// R3: Sofía E-4 (passed: true, 71,43 %) y E-5 (passed: false, 33,33 %).
	t.Run("R3_Sofia_E4_and_E5", func(t *testing.T) {
		for _, tc := range []struct {
			assessmentID   string
			wantPassed     bool
			wantPercentage float64
		}{
			{next.AssessmentReadingID, true, 71.43},
			{next.AssessmentIntegersID, false, 33.33},
		} {
			st, raw := call(t, learning(t), http.MethodGet, "/api/v1/me/wards/assessments/"+tc.assessmentID+"/result", sofiaToken, nil)
			require.Equalf(t, http.StatusOK, st, "%s", raw)
			require.NotContains(t, string(raw), `"review_source"`)
			var res struct {
				Attempt struct {
					Passed     *bool   `json:"passed"`
					Percentage float64 `json:"percentage"`
				} `json:"attempt"`
			}
			require.NoError(t, json.Unmarshal(raw, &res))
			require.NotNil(t, res.Attempt.Passed)
			require.Equal(t, tc.wantPassed, *res.Attempt.Passed)
			require.InDelta(t, tc.wantPercentage, res.Attempt.Percentage, 0.01)
		}
	})

	// Negativos: e1..02 sin asignar (R1/R2 -> 404), Carlos @ Academia (R1/R2 -> 404),
	// archivo ajeno (R2 -> 404), Sofía E-1 sin intento (R3 -> 404) y Diego E-4 sin intento (R3 -> 404).
	t.Run("negativos_404", func(t *testing.T) {
		cases := []struct {
			path, token, wantCode string
		}{
			{"/api/v1/me/wards/materials/" + next.MaterialUnassignedFractionsID, sofiaToken, "MATERIAL_NOT_FOUND"},
			{"/api/v1/me/wards/materials/" + next.MaterialUnassignedFractionsID + "/files/" + next.MaterialFractionsFileID + "/download-url", sofiaToken, "MATERIAL_NOT_FOUND"},
			{"/api/v1/me/wards/materials/" + next.MaterialFractionsID, carlosAcademyToken, "MATERIAL_NOT_FOUND"},
			{"/api/v1/me/wards/materials/" + next.MaterialFractionsID + "/files/" + next.MaterialFractionsFileID + "/download-url", carlosAcademyToken, "MATERIAL_NOT_FOUND"},
			{"/api/v1/me/wards/materials/" + next.MaterialFractionsID + "/files/" + uuid.NewString() + "/download-url", sofiaToken, "MATERIAL_FILE_NOT_FOUND"},
			{"/api/v1/me/wards/assessments/" + next.AssessmentFractionsID + "/result", sofiaToken, "ATTEMPT_NOT_FOUND"},
			{"/api/v1/me/wards/assessments/" + next.AssessmentReadingID + "/result", diegoToken, "ATTEMPT_NOT_FOUND"},
		}
		for _, tc := range cases {
			st, raw := call(t, learning(t), http.MethodGet, tc.path, tc.token, nil)
			require.Equalf(t, http.StatusNotFound, st, "path=%s body=%s", tc.path, raw)
			require.Contains(t, string(raw), tc.wantCode)
		}
	})

	// Cierre del bug 0181 para el representante (antes daba 200; ahora 404 MATERIAL_NOT_FOUND).
	t.Run("bug_0181_closed_for_guardian_with_materials_download_grant", func(t *testing.T) {
		db := roleflow.Get().DB
		grant := entities.RoleGrant{
			ID:      uuid.New(),
			RoleID:  uuid.MustParse(next.RoleGuardianID),
			Pattern: string(enum.PermissionMaterialsDownload),
		}
		require.NoError(t, db.Create(&grant).Error)
		t.Cleanup(func() { _ = db.Delete(&grant).Error })

		guardian := guardianSession(t)
		require.Contains(t, guardian.ActiveContext.Grants.Allow, string(enum.PermissionMaterialsDownload))

		path := "/api/v1/materials/" + next.MaterialFractionsID + "/files/" + next.MaterialFractionsFileID + "/download-url"
		st, raw := call(t, learning(t), http.MethodGet, path, guardian.AccessToken, nil)
		require.Equalf(t, http.StatusNotFound, st, "body=%s", raw)
		require.Contains(t, string(raw), "MATERIAL_NOT_FOUND")
	})
}
