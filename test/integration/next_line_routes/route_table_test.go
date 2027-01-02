//go:build integration

package next_line_routes_test

import (
	"net/http"

	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

// route es una fila de la tabla «Rutas y permisos» de la ficha AR-02.2, con las
// tres rutas del estudiante que suma la HU-02.1, las cuatro de la toma que suma
// la HU-02.2, las dos de lectura del resultado de la HU-02.3, las dos de
// revisión docente de la HU-02.5 y las de acudido de la AR-03.1 y la HU-03.3 (wardRoutes,
// en guardian_routes_test.go). Permission vacío = la ruta solo exige JWT.
// Allowed dice qué roles pasan; el resto recibe lo que afirma requireDeniedCell.
// API dice qué servidor la sirve.
type route struct {
	API        string
	Method     string
	Path       string // con :id donde va el anuncio, el libro, el material, la evaluación o el intento; :file_id, :section_id y :question_index donde van el archivo, la sección y la pregunta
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
	materialPath        = "/api/v1/me/materials/:id"
	materialDownloadURL = "/api/v1/me/materials/:id/sections/:section_id/download-url"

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
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenAnnouncementsListKey, "", http.StatusOK, announcementReaders},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenAnnouncementFormKey, "", http.StatusOK, announcementReaders},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenMyMaterialsListKey, "", http.StatusOK, studentOnly},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenMaterialDetailKey, "", http.StatusOK, studentOnly},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenAssignedAssessmentsListKey, "", http.StatusOK, studentOnly},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenAssessmentTakeKey, "", http.StatusOK, studentOnly},
	{apiPlatform, http.MethodGet, "/api/v1/screen-config/resolve/key/" + next.ScreenAttemptReviewDetailKey, "", http.StatusOK, teacherOnly},
	{apiPlatform, http.MethodGet, announcementsPath, next.PermAnnouncementsRead, http.StatusOK, announcementReaders},
	{apiPlatform, http.MethodGet, announcementsPath + "/:id", next.PermAnnouncementsRead, http.StatusOK, announcementReaders},
	{apiPlatform, http.MethodPost, announcementsPath, next.PermAnnouncementsCreate, http.StatusCreated, announcementWriters},
	{apiPlatform, http.MethodPut, announcementsPath + "/:id", next.PermAnnouncementsUpdate, http.StatusOK, announcementWriters},
	{apiPlatform, http.MethodDelete, announcementsPath + "/:id", next.PermAnnouncementsDelete, http.StatusNoContent, announcementWriters},
	// Las del estudiante (HU-02.1), con ruta y permiso propios desde la AR-06.3:
	// las de `/materials` son del docente. Abre secciones, no archivos (AR-06.15):
	// da 200 porque learning firma con el almacenamiento de la suite (storageEndpoint), sin red.
	{apiLearning, http.MethodGet, myMaterialsPath, next.PermMaterialsStudentRead, http.StatusOK, studentOnly},
	{apiLearning, http.MethodGet, materialPath, next.PermMaterialsStudentRead, http.StatusOK, studentOnly},
	{apiLearning, http.MethodGet, materialDownloadURL, next.PermMaterialsStudentDownload, http.StatusOK, studentOnly},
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
}, append(append(append(append(teachingRoutes, teacherAssessmentEditRoutes...), teacherAssignRoutes...), append(append(append(bookRoutes, bookSectionRoutes...), teacherTopicRoutes...), teacherTopicAssignRoutes...)...), wardRoutes...)...), append(append(append(append(schoolAdminRoutes, unitRoutes...), memberRoutes...), enrollRoutes...), admissionRoutes...)...)
