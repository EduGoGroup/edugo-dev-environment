//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/entities"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

// route es una fila de la tabla «Rutas y permisos» de la ficha AR-02.2, con las
// tres rutas del estudiante que suma la HU-02.1, las cuatro de la toma que suma
// la HU-02.2, las dos de lectura del resultado de la HU-02.3, las dos de
// revisión docente de la HU-02.5 y las de acudido de la AR-03.1 y la HU-03.3 (wardRoutes,
// en guardian_routes_test.go). Permission vacío = la ruta solo exige JWT.
// Allowed dice qué roles pasan; el resto recibe 403 INSUFFICIENT_PERMISSIONS.
// API dice qué servidor la sirve.
type route struct {
	API        string
	Method     string
	Path       string // con :id donde va el anuncio, el material, la evaluación o el intento; :file_id y :question_index donde van el archivo y la pregunta
	Permission string
	OK         int
	Allowed    []string
}

const (
	apiPlatform = "platform"
	apiLearning = "learning"
	apiAcademic = "academic"

	announcementsPath   = "/api/v1/announcements"
	myMaterialsPath     = "/api/v1/me/materials"
	materialPath        = "/api/v1/materials/:id"
	materialDownloadURL = "/api/v1/materials/:id/files/:file_id/download-url"

	// La toma (HU-02.2): la lista, empezar (sobre E-1, sin máximo), guardar una
	// respuesta y entregar (sobre un intento que abre la propia prueba).
	assignedAssessmentsPath = "/api/v1/me/assigned-assessments"
	assessmentStartPath     = "/api/v1/assessments/:id/start"
	attemptAnswerPath       = "/api/v1/attempts/:id/answers/:question_index"
	attemptSubmitPath       = "/api/v1/attempts/:id/submit"

	// El resultado (HU-02.3): el de un intento (el aprobado de E-4, sembrado) y
	// los intentos de la estudiante, que «Ver mi último resultado» filtra.
	attemptResultsPath = "/api/v1/attempts/:id/results"
	myAttemptsPath     = "/api/v1/me/attempts"

	// Revisión docente (HU-02.5): la lista de evaluaciones del docente (acotada
	// por autoría si el token trae `content.assessments.create`, propuesta 2) y
	// la lista hija de intentos de una evaluación.
	assessmentsPath        = "/api/v1/assessments"
	assessmentAttemptsPath = "/api/v1/assessments/:id/attempts"

	// Calificación y cierre de revisión (HU-02.6): detalle del intento,
	// calificación de una respuesta y cierre de la revisión.
	attemptReviewDetailPath   = "/api/v1/attempts/:id/review"
	attemptReviewAnswerPath   = "/api/v1/attempts/:id/answers/:answer_id/review"
	attemptReviewFinalizePath = "/api/v1/attempts/:id/finalize"
)

var (
	everyRole           = []string{next.RoleTeacher, next.RoleStudent, next.RoleGuardian, next.RoleSchoolAdmin}
	announcementReaders = []string{next.RoleTeacher, next.RoleGuardian, next.RoleSchoolAdmin}
	announcementWriters = []string{next.RoleTeacher, next.RoleSchoolAdmin}
	teacherOnly         = []string{next.RoleTeacher}
	studentOnly         = []string{next.RoleStudent}
)

// routeTable son las rutas de platform, learning y academic de la tabla. Las de
// identity (canje y contextos) se recorren aparte porque no llevan permiso.
var routeTable = append(append([]route{
	{apiPlatform, http.MethodGet, "/api/v1/menu", "", http.StatusOK, everyRole},
	{apiPlatform, http.MethodGet, "/api/v1/sync/bundle", "", http.StatusOK, everyRole},
	{apiPlatform, http.MethodPost, "/api/v1/sync/delta", "", http.StatusOK, everyRole},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenAnnouncementsListKey, "", http.StatusOK, everyRole},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenAnnouncementFormKey, "", http.StatusOK, everyRole},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenMyMaterialsListKey, "", http.StatusOK, everyRole},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenMaterialDetailKey, "", http.StatusOK, everyRole},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenAssignedAssessmentsListKey, "", http.StatusOK, everyRole},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenAssessmentTakeKey, "", http.StatusOK, everyRole},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenAttemptReviewDetailKey, "", http.StatusOK, everyRole},
	{apiPlatform, http.MethodGet, announcementsPath, next.PermAnnouncementsRead, http.StatusOK, announcementReaders},
	{apiPlatform, http.MethodGet, announcementsPath + "/:id", next.PermAnnouncementsRead, http.StatusOK, announcementReaders},
	{apiPlatform, http.MethodPost, announcementsPath, next.PermAnnouncementsCreate, http.StatusCreated, announcementWriters},
	{apiPlatform, http.MethodPut, announcementsPath + "/:id", next.PermAnnouncementsUpdate, http.StatusOK, announcementWriters},
	{apiPlatform, http.MethodDelete, announcementsPath + "/:id", next.PermAnnouncementsDelete, http.StatusNoContent, announcementWriters},
	// Las del estudiante (HU-02.1). download-url da 200 porque learning firma
	// con el almacenamiento de la suite (storageEndpoint), sin red.
	{apiLearning, http.MethodGet, myMaterialsPath, next.PermMaterialsRead, http.StatusOK, studentOnly},
	{apiLearning, http.MethodGet, materialPath, next.PermMaterialsRead, http.StatusOK, studentOnly},
	{apiLearning, http.MethodGet, materialDownloadURL, next.PermMaterialsDownload, http.StatusOK, studentOnly},
	// Las de la toma (HU-02.2). `start` crea (o reanuda) un intento: 201.
	{apiLearning, http.MethodGet, assignedAssessmentsPath, next.PermAssessmentsStudentRead, http.StatusOK, studentOnly},
	{apiLearning, http.MethodPost, assessmentStartPath, next.PermAssessmentsStudentAttempt, http.StatusCreated, studentOnly},
	{apiLearning, http.MethodPut, attemptAnswerPath, next.PermAssessmentsStudentAttempt, http.StatusOK, studentOnly},
	{apiLearning, http.MethodPost, attemptSubmitPath, next.PermAssessmentsStudentAttempt, http.StatusOK, studentOnly},
	// Las del resultado (HU-02.3), las dos de lectura.
	{apiLearning, http.MethodGet, attemptResultsPath, next.PermAssessmentsStudentRead, http.StatusOK, studentOnly},
	{apiLearning, http.MethodGet, myAttemptsPath, next.PermAssessmentsStudentRead, http.StatusOK, studentOnly},
	// Las de revisión docente (HU-02.5).
	{apiLearning, http.MethodGet, assessmentsPath, next.PermAssessmentsRead, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodGet, assessmentAttemptsPath, next.PermAssessmentsReview, http.StatusOK, teacherOnly},
	// Las de calificación y cierre de revisión (HU-02.6).
	{apiLearning, http.MethodGet, attemptReviewDetailPath, next.PermAssessmentsReview, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPost, attemptReviewAnswerPath, next.PermAssessmentsReview, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPost, attemptReviewFinalizePath, next.PermAssessmentsReview, http.StatusOK, teacherOnly},
}, wardRoutes...), append(append(append(schoolAdminRoutes, unitRoutes...), memberRoutes...), enrollRoutes...)...)

// server devuelve el servidor que sirve la ruta.
func (r route) server(t *testing.T) *httptest.Server {
	t.Helper()
	switch r.API {
	case apiLearning:
		return learning(t)
	case apiAcademic:
		return academic(t)
	default:
		return platform(t)
	}
}

// concretePath pone ids reales en los marcadores: en learning, el material y el
// archivo sembrados, E-1 para empezar y, para guardar y entregar, un intento de
// E-1 que la estudiante abre aquí; en platform, un anuncio propio del docente
// creado aquí (el PUT y el DELETE lo consumen).
func (r route) concretePath(t *testing.T, teacherBearer, studentBearer, authorBearer string) string {
	t.Helper()
	path := r.Path
	if r.API == apiLearning {
		switch r.Path {
		case assessmentStartPath:
			return strings.Replace(path, ":id", next.AssessmentFractionsID, 1)
		case attemptResultsPath:
			return strings.Replace(path, ":id", next.AttemptReadingPassedID, 1)
		case wardAssessmentResultPath:
			return strings.Replace(path, ":assessment_id", next.AssessmentReadingID, 1)
		case wardMaterialDetailPath, wardMaterialDownloadURLPath:
			path = strings.Replace(path, ":file_id", next.MaterialFractionsFileID, 1)
			return strings.Replace(path, ":material_id", next.MaterialFractionsID, 1)
		case assessmentAttemptsPath:
			return strings.Replace(path, ":id", next.AssessmentReviewID, 1)
		case attemptReviewDetailPath:
			return strings.Replace(path, ":id", next.AttemptReviewMateoID, 1)
		case attemptReviewAnswerPath:
			attemptID, answerID := openPendingReviewAttempt(t, studentBearer, teacherBearer)
			path = strings.Replace(path, ":answer_id", answerID, 1)
			return strings.Replace(path, ":id", attemptID, 1)
		case attemptReviewFinalizePath:
			attemptID, _ := openPendingReviewAttempt(t, studentBearer, teacherBearer)
			return strings.Replace(path, ":id", attemptID, 1)
		case attemptAnswerPath, attemptSubmitPath:
			path = strings.Replace(path, ":question_index", "0", 1)
			return strings.Replace(path, ":id", openAttempt(t, studentBearer), 1)
		}
		path = strings.Replace(path, ":file_id", next.MaterialFractionsFileID, 1)
		return strings.Replace(path, ":id", next.MaterialFractionsID, 1)
	}
	if r.API == apiAcademic {
		return academicConcretePath(t, r)
	}
	if strings.Contains(path, ":id") {
		path = strings.Replace(path, ":id", createAnnouncement(t, authorBearer), 1)
	}
	return path
}

func (r route) allows(role string) bool {
	for _, allowed := range r.Allowed {
		if allowed == role {
			return true
		}
	}
	return false
}

// body es el cuerpo que la ruta necesita para pasar la validación.
func (r route) body() any {
	if b, ok := academicBody(r); ok {
		return b
	}
	switch {
	case r.Path == attemptAnswerPath:
		// La primera de E-1 es de opción: la respuesta es el texto de la opción.
		return map[string]any{"answer": "2/4", "time_spent_seconds": 5}
	case r.Path == attemptReviewAnswerPath:
		return map[string]any{"points_awarded": 1.0, "feedback": "next_line_routes"}
	case r.Path == attemptReviewFinalizePath:
		return map[string]any{"teacher_feedback": "next_line_routes"}
	case r.Path == assessmentStartPath, r.Path == attemptSubmitPath:
		return nil
	case r.Method == http.MethodPost && r.Path == announcementsPath:
		return map[string]any{"title": "next_line_routes", "body": "cuerpo", "scope": "school"}
	case r.Method == http.MethodPut:
		return map[string]any{"title": "next_line_routes (editado)"}
	case r.Method == http.MethodPost:
		return map[string]any{"hashes": map[string]string{}}
	}
	return nil
}

// createAnnouncement crea un anuncio propio del docente y devuelve su id.
func createAnnouncement(t *testing.T, bearer string) string {
	t.Helper()
	status, raw := call(t, platform(t), http.MethodPost, announcementsPath, bearer,
		map[string]any{"title": "next_line_routes propio", "body": "cuerpo", "scope": "school"})
	require.Equalf(t, http.StatusCreated, status, "crear anuncio: %s", raw)
	var out struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(raw, &out))
	require.NotEmpty(t, out.ID, "anuncio sin id: %s", raw)
	return out.ID
}

// openAttempt abre (o reanuda) como la estudiante un intento de E-1, que no
// tiene máximo ni ventana, y devuelve su id.
func openAttempt(t *testing.T, studentBearer string) string {
	t.Helper()
	path := strings.Replace(assessmentStartPath, ":id", next.AssessmentFractionsID, 1)
	status, raw := call(t, learning(t), http.MethodPost, path, studentBearer, nil)
	require.Equalf(t, http.StatusCreated, status, "abrir un intento de E-1: %s", raw)
	var out struct {
		Attempt struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"attempt"`
	}
	require.NoError(t, json.Unmarshal(raw, &out))
	require.NotEmpty(t, out.Attempt.ID, "intento sin id: %s", raw)
	return out.Attempt.ID
}

// TestIdentityRoutes recorre las filas de identity: el canje (los tres roles) y
// los contextos (docente y estudiante). Los del representante, en
// TestGuardianIdentityRoutes.
func TestIdentityRoutes(t *testing.T) {
	identity := roleflow.Get().Server

	t.Run("teacher exchange leaves the school to choose", func(t *testing.T) {
		s := exchange(t, next.TeacherEmail)
		require.Nil(t, s.ActiveContext, "con dos escuelas el canje no elige contexto")
		require.Len(t, s.Schools, 2)
	})

	t.Run("student exchange resolves alone with her materials", func(t *testing.T) {
		s := exchange(t, next.StudentEmail)
		require.NotNil(t, s.ActiveContext, "con una escuela y un aula el canje entra directo")
		require.Equal(t, next.RoleStudent, s.ActiveContext.RoleName)
		require.Equal(t, next.SchoolSanIgnacioID, s.ActiveContext.SchoolID)
		require.Equal(t, next.UnitFifthAID, s.ActiveContext.AcademicUnitID)
		// HU-02.1: los dos grants de sus materiales y su lista como landing (la
		// del rol), no el `dashboard-home` por defecto de identity. HU-02.2: los
		// dos de sus evaluaciones, explícitos.
		require.ElementsMatch(t, []string{next.PermMaterialsRead, next.PermMaterialsDownload,
			next.PermAssessmentsStudentRead, next.PermAssessmentsStudentAttempt},
			s.ActiveContext.Grants.Allow)
		require.Equal(t, next.ScreenMyMaterialsListKey, s.ActiveContext.Landing)
	})

	t.Run("super_admin exchange", func(t *testing.T) {
		exchange(t, next.SuperEmail)
	})

	sessions := map[string]session{
		next.RoleTeacher: teacherSession(t),
		next.RoleStudent: exchange(t, next.StudentEmail),
	}
	require.Equal(t, next.ScreenAnnouncementsListKey, sessions[next.RoleTeacher].ActiveContext.Landing)
	require.ElementsMatch(t,
		[]string{
			next.PermAnnouncementsRead, next.PermAnnouncementsCreate, next.PermAnnouncementsUpdate, next.PermAnnouncementsDelete,
			next.PermAssessmentsRead, next.PermAssessmentsReview, next.PermAssessmentsCreate,
		},
		sessions[next.RoleTeacher].ActiveContext.Grants.Allow)

	for role, s := range sessions {
		t.Run(role+" contexts", func(t *testing.T) {
			status, raw := roleflow.GetJSON(t, identity, "/api/v1/auth/contexts", s.AccessToken)
			require.Equalf(t, http.StatusOK, status, "%s", raw)

			status, raw = roleflow.GetJSON(t, identity,
				"/api/v1/auth/contexts/schools/"+next.SchoolSanIgnacioID+"/units", s.AccessToken)
			require.Equalf(t, http.StatusOK, status, "%s", raw)

			status, raw = roleflow.SwitchSubject(t, identity, s.AccessToken, "",
				next.SchoolSanIgnacioID, next.UnitFifthAID)
			require.Equalf(t, http.StatusOK, status, "%s", raw)
		})
	}
}

// TestRouteTable recorre routeTable celda a celda, por rol. Permitida = el
// status de la tabla; denegada = 403 con INSUFFICIENT_PERMISSIONS.
func TestRouteTable(t *testing.T) {
	require.Len(t, routeTable, 76, "la tabla lleva 76 filas: sube el número al añadir una ruta")
	sessions := map[string]session{
		next.RoleTeacher:     teacherSession(t),
		next.RoleStudent:     exchange(t, next.StudentEmail),
		next.RoleGuardian:    guardianSession(t),
		next.RoleSchoolAdmin: schoolAdminSession(t),
	}

	for _, r := range routeTable {
		for role, s := range sessions {
			t.Run(role+" "+r.Method+" "+r.Path, func(t *testing.T) {
				authorBearer := sessions[next.RoleTeacher].AccessToken
				if r.API == apiPlatform && r.Method != http.MethodGet && r.allows(role) {
					authorBearer = s.AccessToken
				}
				path := r.concretePath(t, sessions[next.RoleTeacher].AccessToken, sessions[next.RoleStudent].AccessToken, authorBearer)
				status, raw := call(t, r.server(t), r.Method, path, s.AccessToken, r.body())
				if r.allows(role) {
					require.Equalf(t, r.OK, status, "%s", raw)
					return
				}
				if s.ActiveContext.AcademicUnitID == "" && requiresUnit(r) {
					requireNoActiveUnit(t, role+" "+r.Method+" "+r.Path, status, raw)
					return
				}
				requireDenied(t, role+" "+r.Method+" "+r.Path, status, raw)
			})
		}
	}
}

// TestSeededAnnouncements afirma las dos filas sembradas: el docente lee la
// suya y no puede editar la de otra autora (403 de autoría, sin code).
func TestSeededAnnouncements(t *testing.T) {
	teacher := teacherSession(t)

	status, raw := call(t, platform(t), http.MethodGet, announcementsPath+"/"+next.AnnouncementMathTestID, teacher.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)

	status, raw = call(t, platform(t), http.MethodPut, announcementsPath+"/"+next.AnnouncementOtherAuthorID,
		teacher.AccessToken, map[string]any{"title": "no debería cambiar"})
	require.Equalf(t, http.StatusForbidden, status, "%s", raw)
	require.Contains(t, string(raw), "not the author of this announcement")
	require.NotContains(t, string(raw), codeInsufficientPermissions)

	var title string
	require.NoError(t, roleflow.Get().DB.Raw(
		"SELECT title FROM academic.announcements WHERE id = ?", next.AnnouncementOtherAuthorID).Scan(&title).Error)
	require.Equal(t, next.OtherAuthorAnnouncementTitle, title)
}

// TestRouteTableBitesWithoutTheGrant es el caso rojo de la tabla: sin el grant
// de lectura, la celda que la tabla da por permitida al docente responde 403.
// El grant se quita antes del canje (los grants viajan en el Context Token) y
// se repone al terminar.
func TestRouteTableBitesWithoutTheGrant(t *testing.T) {
	db := roleflow.Get().DB

	var grant entities.RoleGrant
	require.NoError(t, db.Where("role_id = ? AND pattern = ?", next.RoleTeacherID, next.PermAnnouncementsRead).
		First(&grant).Error)
	require.NoError(t, db.Delete(&grant).Error)
	t.Cleanup(func() { require.NoError(t, db.Create(&grant).Error) })

	teacher := teacherSession(t)
	require.NotContains(t, teacher.ActiveContext.Grants.Allow, next.PermAnnouncementsRead)

	status, raw := call(t, platform(t), http.MethodGet, announcementsPath, teacher.AccessToken, nil)
	requireDenied(t, "docente sin el grant de lectura", status, raw)
}

// TestSeededMaterial afirma lo que la HU-02.1 siembra para la estudiante: su
// lista trae exactamente el material de Matemáticas de 5to A, su detalle lista
// el archivo, y la URL firmada apunta a la clave sembrada de ese archivo.
func TestSeededMaterial(t *testing.T) {
	student := exchange(t, next.StudentEmail)

	status, raw := call(t, learning(t), http.MethodGet, myMaterialsPath, student.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	var list struct {
		Materials []struct {
			ID        string `json:"id"`
			FileCount int    `json:"file_count"`
		} `json:"materials"`
		Total int `json:"total"`
	}
	require.NoError(t, json.Unmarshal(raw, &list), "%s", raw)
	require.Len(t, list.Materials, 1, "%s", raw)
	require.Equal(t, next.MaterialFractionsID, list.Materials[0].ID)
	require.Equal(t, 1, list.Materials[0].FileCount)
	require.Equal(t, 1, list.Total)

	path := strings.Replace(materialPath, ":id", next.MaterialFractionsID, 1)
	status, raw = call(t, learning(t), http.MethodGet, path, student.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	var detail struct {
		ID    string `json:"id"`
		Files []struct {
			ID       string `json:"id"`
			FileType string `json:"file_type"`
		} `json:"files"`
	}
	require.NoError(t, json.Unmarshal(raw, &detail), "%s", raw)
	require.Equal(t, next.MaterialFractionsID, detail.ID)
	require.Len(t, detail.Files, 1, "%s", raw)
	require.Equal(t, next.MaterialFractionsFileID, detail.Files[0].ID)
	require.Equal(t, "application/pdf", detail.Files[0].FileType)

	path = strings.Replace(strings.Replace(materialDownloadURL, ":file_id", next.MaterialFractionsFileID, 1),
		":id", next.MaterialFractionsID, 1)
	status, raw = call(t, learning(t), http.MethodGet, path, student.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	var signed struct {
		URL       string `json:"url"`
		ExpiresAt string `json:"expires_at"`
	}
	require.NoError(t, json.Unmarshal(raw, &signed), "%s", raw)
	require.True(t, strings.HasPrefix(signed.URL, storageEndpoint+"/"+storageBucket+"/"), signed.URL)
	require.Contains(t, signed.URL, "materials/"+next.MaterialFractionsID+"/files/"+next.MaterialFractionsFileID)
	require.Contains(t, signed.URL, "X-Amz-Signature=", "la firma va en la consulta")
	require.NotEmpty(t, signed.ExpiresAt)
}

// TestSeededAssessmentsAndTheirLimits afirma lo que siembran la HU-02.2 y la
// HU-02.5 (R-146) para la estudiante: su lista trae las seis evaluaciones de
// 5to A y cada una de E-3, E-4 y E-5 responde a `start` con el 409 de su
// límite, sin recrear la base.
func TestSeededAssessmentsAndTheirLimits(t *testing.T) {
	student := exchange(t, next.StudentEmail)

	status, raw := call(t, learning(t), http.MethodGet, assignedAssessmentsPath, student.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	var list struct {
		Assessments []struct {
			Assessment struct {
				ID string `json:"id"`
			} `json:"assessment"`
		} `json:"assessments"`
		Total int `json:"total"`
	}
	require.NoError(t, json.Unmarshal(raw, &list), "%s", raw)
	var ids []string
	for _, row := range list.Assessments {
		ids = append(ids, row.Assessment.ID)
	}
	require.ElementsMatch(t, []string{
		next.AssessmentFractionsID, next.AssessmentTimedID, next.AssessmentClosedID,
		next.AssessmentReadingID, next.AssessmentIntegersID, next.AssessmentReviewID,
	}, ids, "%s", raw)
	require.Equal(t, 6, list.Total)

	for assessmentID, code := range map[string]string{
		next.AssessmentClosedID:   "ATTEMPT_WINDOW_CLOSED",
		next.AssessmentReadingID:  "ASSESSMENT_ALREADY_PASSED",
		next.AssessmentIntegersID: "ATTEMPT_MAX_REACHED",
	} {
		path := strings.Replace(assessmentStartPath, ":id", assessmentID, 1)
		status, raw := call(t, learning(t), http.MethodPost, path, student.AccessToken, nil)
		require.Equalf(t, http.StatusConflict, status, "%s: %s", assessmentID, raw)
		var out struct {
			Code string `json:"code"`
		}
		require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
		require.Equalf(t, code, out.Code, "%s: %s", assessmentID, raw)
	}
}

// TestSeededResultOfE4 afirma el resultado que la HU-02.3 pinta en la receta B:
// el intento aprobado de E-4 trae, por respuesta, el resultado que deriva el
// servidor (una correcta, una incorrecta con la correcta, una parcial con el
// comentario de la docente y una cancelada), `passed` verdadero y el
// comentario general; y `/me/attempts` de E-4 lo da cerrado.
func TestSeededResultOfE4(t *testing.T) {
	student := exchange(t, next.StudentEmail)

	path := strings.Replace(attemptResultsPath, ":id", next.AttemptReadingPassedID, 1)
	status, raw := call(t, learning(t), http.MethodGet, path, student.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	var result struct {
		Attempt struct {
			Status          string  `json:"status"`
			Passed          *bool   `json:"passed"`
			TeacherFeedback *string `json:"teacher_feedback"`
		} `json:"attempt"`
		Answers []struct {
			Outcome       string  `json:"outcome"`
			CorrectAnswer *string `json:"correct_answer"`
			Feedback      *string `json:"feedback"`
			ReviewSource  *string `json:"review_source"`
		} `json:"answers"`
	}
	require.NoError(t, json.Unmarshal(raw, &result), "%s", raw)
	require.Equal(t, "completed", result.Attempt.Status)
	require.NotNil(t, result.Attempt.Passed)
	require.True(t, *result.Attempt.Passed)
	require.NotNil(t, result.Attempt.TeacherFeedback)
	require.Equal(t, next.ReadingAttemptFeedback, *result.Attempt.TeacherFeedback)
	var outcomes []string
	for _, answer := range result.Answers {
		outcomes = append(outcomes, answer.Outcome)
		require.Nil(t, answer.ReviewSource, "al alumno no le llega quién corrigió: %s", raw)
	}
	require.Equal(t, []string{"correct", "incorrect", "partial", "cancelled"}, outcomes, "%s", raw)
	require.NotNil(t, result.Answers[1].CorrectAnswer, "show_correct_answers: la incorrecta trae la correcta")
	require.NotNil(t, result.Answers[2].Feedback)
	require.Equal(t, next.ReadingOpenReviewFeedback, *result.Answers[2].Feedback)

	status, raw = call(t, learning(t), http.MethodGet, myAttemptsPath+"?assessment_id="+next.AssessmentReadingID,
		student.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	var mine struct {
		Attempts []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"attempts"`
	}
	require.NoError(t, json.Unmarshal(raw, &mine), "%s", raw)
	require.Len(t, mine.Attempts, 1, "%s", raw)
	require.Equal(t, next.AttemptReadingPassedID, mine.Attempts[0].ID)
	require.Equal(t, "completed", mine.Attempts[0].Status)
}

// TestSeededTeacherReviewAssessments afirma lo que la HU-02.5 siembra para la
// docente: `GET /api/v1/assessments` trae sus seis evaluaciones (incluida
// «Evaluación de geometría»), `GET /api/v1/assessments/:id/attempts` con
// `pending_review` y sin filtro trae los dos intentos de relleno, con
// `completed` responde `200 []`, y una evaluación inexistente responde `200 []`
// (pregunta abierta a de la ficha).
func TestSeededTeacherReviewAssessments(t *testing.T) {
	teacher := teacherSession(t)

	status, raw := call(t, learning(t), http.MethodGet, assessmentsPath+"?page=1&limit=20", teacher.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	var list struct {
		Assessments []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"assessments"`
		Total int `json:"total"`
	}
	require.NoError(t, json.Unmarshal(raw, &list), "%s", raw)
	require.Equal(t, 6, list.Total, "%s", raw)
	var foundReview bool
	for _, a := range list.Assessments {
		if a.ID == next.AssessmentReviewID && a.Title == next.ReviewAssessmentTitle {
			foundReview = true
		}
	}
	require.True(t, foundReview, "falta Evaluación de geometría en %s", raw)

	base := strings.Replace(assessmentAttemptsPath, ":id", next.AssessmentReviewID, 1)
	status, raw = call(t, learning(t), http.MethodGet, base+"?status=pending_review", teacher.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	var pending []struct {
		ID          string `json:"id"`
		Status      string `json:"status"`
		ReviewStage string `json:"review_stage"`
	}
	require.NoError(t, json.Unmarshal(raw, &pending), "%s", raw)
	require.Len(t, pending, 2, "%s", raw)
	require.ElementsMatch(t, []string{next.AttemptReviewMateoID, next.AttemptReviewValentinaID},
		[]string{pending[0].ID, pending[1].ID})
	for _, item := range pending {
		require.Equal(t, "pending_review", item.Status)
		require.NotEqual(t, "ai_reviewed", item.ReviewStage, "el seed no siembra revisión de IA")
	}

	status, raw = call(t, learning(t), http.MethodGet, base+"?status=completed", teacher.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	require.JSONEq(t, `[]`, string(raw))

	status, raw = call(t, learning(t), http.MethodGet, base, teacher.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	var all []map[string]any
	require.NoError(t, json.Unmarshal(raw, &all), "%s", raw)
	require.Len(t, all, 2, "%s", raw)

	missingPath := strings.Replace(assessmentAttemptsPath, ":id", "00000000-0000-0000-0000-000000000099", 1)
	status, raw = call(t, learning(t), http.MethodGet, missingPath, teacher.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "evaluación inexistente: %s", raw)
	require.JSONEq(t, `[]`, string(raw))
}
