//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/EduGoGroup/edugo-infrastructure/postgres/entities"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
	"github.com/EduGoGroup/edugo-shared/common/types/enum"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
)

// topicSection es una sección de un tema, como la dan las rutas del alumno y del representante.
type topicSection struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	PageFrom      int    `json:"page_from"`
	PageTo        int    `json:"page_to"`
	SortOrder     int    `json:"sort_order"`
	AuthorName    string `json:"author_name"`
	BookID        string `json:"book_id"`
	BookTitle     string `json:"book_title"`
	FileSizeBytes int64  `json:"file_size_bytes"`
	MediaType     string `json:"media_type"`
}

// seededTopicSections son las dos de «Fracciones equivalentes», una de cada docente. El tamaño es
// el del libro entero.
var seededTopicSections = []topicSection{
	{next.BookSectionFractionsID, "Fracciones equivalentes", 1, 2, 1, "Maria Martinez",
		next.BookFractionsID, next.BookFractionsTitle, next.MaterialFractionsFileSize, "application/pdf"},
	{next.BookSectionExercisesID, "Tabla y ejercicios", 2, 2, 2, "Pedro Gonzalez",
		next.BookFractionsID, next.BookFractionsTitle, next.MaterialFractionsFileSize, "application/pdf"},
}

// requireSeededTopicDetail afirma el detalle de «Fracciones equivalentes»: sus secciones, sin
// etiquetas y sin nada de archivos.
func requireSeededTopicDetail(t *testing.T, path, bearer string) {
	t.Helper()
	status, raw := call(t, learning(t), http.MethodGet, path, bearer, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	var detail struct {
		ID           string         `json:"id"`
		Tags         []string       `json:"tags"`
		SectionCount int            `json:"section_count"`
		Sections     []topicSection `json:"sections"`
	}
	require.NoError(t, json.Unmarshal(raw, &detail), "%s", raw)
	require.Equal(t, next.MaterialFractionsID, detail.ID)
	require.Empty(t, detail.Tags)
	require.Equal(t, seededTopicSections, detail.Sections)
	require.Equal(t, len(seededTopicSections), detail.SectionCount)
	require.NotContains(t, string(raw), `"files"`)
	require.NotContains(t, string(raw), `"file_count"`)
}

// TestStudentAndGuardianReadTheSameTopics: est.sofia y tutor.mendoza ven los mismos temas, con las
// mismas secciones en el mismo orden, cada uno por sus rutas; y abrir cada sección da el mismo PDF.
func TestStudentAndGuardianReadTheSameTopics(t *testing.T) {
	type topic struct {
		ID       string
		Sections []topicSection
		PDFs     []string
	}
	read := func(list, bearer string) []topic {
		var topics []topic
		for _, item := range learningJSON(t, http.MethodGet, list, bearer, nil, http.StatusOK)["materials"].([]any) {
			seen := topic{ID: item.(map[string]any)["id"].(string)}
			path := list + "/" + seen.ID
			status, raw := call(t, learning(t), http.MethodGet, path, bearer, nil)
			require.Equalf(t, http.StatusOK, status, "%s", raw)
			require.NoError(t, json.Unmarshal(raw, &seen), "%s", raw)
			for _, section := range seen.Sections {
				signed := learningJSON(t, http.MethodGet, path+"/sections/"+section.ID+"/download-url", bearer, nil, http.StatusOK)
				pdf, _, _ := strings.Cut(signed["url"].(string), "?")
				seen.PDFs = append(seen.PDFs, pdf)
			}
			topics = append(topics, seen)
		}
		return topics
	}

	student := read(myMaterialsPath, exchange(t, next.StudentEmail).AccessToken)
	pdf := storageEndpoint + "/" + storageBucket + "/" + next.BookObjectKey(next.BookFractionsID)
	require.Equal(t, []topic{{next.MaterialFractionsID, seededTopicSections, []string{pdf, pdf}}}, student)
	require.Equal(t, student, read(wardMaterialsPath, guardianSession(t).AccessToken))
}

// TestRetiredTopicRoutesAreGone: academic ya no sirve la lista del representante, ni learning las
// descargas por archivo del alumno y del representante. Con un token que sí vale, es el 404 de una
// ruta que no existe, no el de un tema.
func TestRetiredTopicRoutesAreGone(t *testing.T) {
	student, guardian := exchange(t, next.StudentEmail).AccessToken, guardianSession(t).AccessToken
	status, raw := call(t, academic(t), http.MethodGet, wardGradesPath, guardian, nil)
	require.Equalf(t, http.StatusOK, status, "el token vale en academic: %s", raw)

	file := "/" + next.MaterialFractionsID + "/files/" + next.MaterialFractionsFileID + "/download-url"
	for _, tc := range []struct {
		name, path, token string
		server            func(*testing.T) *httptest.Server
	}{
		{"academic ward list", wardMaterialsPath, guardian, academic},
		{"student file", myMaterialsPath + file, student, learning},
		{"ward file", wardMaterialsPath + file, guardian, learning},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, raw := call(t, tc.server(t), http.MethodGet, tc.path, tc.token, nil)
			require.Equalf(t, http.StatusNotFound, status, "%s", raw)
			require.Equal(t, "404 page not found", string(raw))
		})
	}
}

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
			requireSeededTopicDetail(t, "/api/v1/me/wards/materials/"+next.MaterialFractionsID, tc.token)

			st2, raw2 := call(t, learning(t), http.MethodGet,
				"/api/v1/me/wards/materials/"+next.MaterialFractionsID+"/sections/"+next.BookSectionFractionsID+"/download-url?disposition=inline",
				tc.token, nil)
			require.Equalf(t, http.StatusOK, st2, "%s", raw2)
			var dl struct {
				URL       string `json:"url"`
				ExpiresAt string `json:"expires_at"`
			}
			require.NoError(t, json.Unmarshal(raw2, &dl))
			require.Contains(t, dl.URL, next.BookObjectKey(next.BookFractionsID))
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
	// sección que no está en el tema (R2 -> 404), Sofía E-1 sin intento (R3 -> 404) y Diego E-4 sin intento (R3 -> 404).
	t.Run("negativos_404", func(t *testing.T) {
		cases := []struct {
			path, token, wantCode string
		}{
			{"/api/v1/me/wards/materials/" + next.MaterialUnassignedFractionsID, sofiaToken, "MATERIAL_NOT_FOUND"},
			{"/api/v1/me/wards/materials/" + next.MaterialUnassignedFractionsID + "/sections/" + next.BookSectionFractionsID + "/download-url", sofiaToken, "MATERIAL_NOT_FOUND"},
			{"/api/v1/me/wards/materials/" + next.MaterialFractionsID, carlosAcademyToken, "MATERIAL_NOT_FOUND"},
			{"/api/v1/me/wards/materials/" + next.MaterialFractionsID + "/sections/" + next.BookSectionFractionsID + "/download-url", carlosAcademyToken, "MATERIAL_NOT_FOUND"},
			{"/api/v1/me/wards/materials/" + next.MaterialFractionsID + "/sections/" + uuid.NewString() + "/download-url", sofiaToken, "SECTION_NOT_FOUND"},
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
