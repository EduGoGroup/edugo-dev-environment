//go:build integration

package next_line_routes_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

// Las rutas de los temas del docente (AR-06.13b): todas las que abren sus cinco permisos. Las del
// alumno son las de /me/materials.
const (
	topicsPath             = "/api/v1/materials"
	topicCatalogPath       = "/api/v1/materials/catalog"
	topicPathByID          = "/api/v1/materials/:id"
	topicTagsPath          = "/api/v1/materials/:id/tags"
	topicImportPath        = "/api/v1/materials/:id/import"
	topicAssignmentsPath   = "/api/v1/materials/:id/assignments"
	topicSectionsPath      = "/api/v1/materials/:id/sections"
	topicSectionPath       = "/api/v1/materials/:id/sections/:section_id"
	topicSectionURLPath    = "/api/v1/materials/:id/sections/:section_id/download-url"
	topicFilesPath         = "/api/v1/materials/:id/files"
	topicFilePath          = "/api/v1/materials/:id/files/:file_id"
	topicFileCompletePath  = "/api/v1/materials/:id/files/:file_id/upload-complete"
	topicFileURLPath       = "/api/v1/materials/:id/files/:file_id/download-url"
	assessmentTopicsPath   = "/api/v1/materials/by-assessment/:assessment_id/links"
	assessmentTopicPathFor = "/api/v1/materials/by-assessment/:assessment_id/links/:id"

	newTopicTitle = "Tema de next_line_routes"
)

var topicFileRoutes = []route{
	{apiLearning, http.MethodPost, topicFilesPath, next.PermMaterialsCreate, http.StatusCreated, teacherOnly},
	{apiLearning, http.MethodPost, topicFileCompletePath, next.PermMaterialsCreate, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodGet, topicFileURLPath, next.PermMaterialsDownload, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodDelete, topicFilePath, next.PermMaterialsUpdate, http.StatusNoContent, teacherOnly},
}

var teacherTopicRoutes = append([]route{
	{apiLearning, http.MethodGet, topicsPath, next.PermMaterialsRead, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodGet, topicCatalogPath, next.PermMaterialsRead, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodGet, topicPathByID, next.PermMaterialsRead, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPut, topicTagsPath, next.PermMaterialsRead, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPost, topicsPath, next.PermMaterialsCreate, http.StatusCreated, teacherOnly},
	{apiLearning, http.MethodPost, topicImportPath, next.PermMaterialsCreate, http.StatusCreated, teacherOnly},
	{apiLearning, http.MethodPut, topicPathByID, next.PermMaterialsUpdate, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodDelete, topicPathByID, next.PermMaterialsDelete, http.StatusNoContent, teacherOnly},
	{apiLearning, http.MethodPost, topicSectionsPath, next.PermMaterialsUpdate, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPut, topicSectionsPath, next.PermMaterialsUpdate, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodDelete, topicSectionPath, next.PermMaterialsUpdate, http.StatusNoContent, teacherOnly},
	{apiLearning, http.MethodGet, topicSectionURLPath, next.PermMaterialsDownload, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPost, topicAssignmentsPath, next.PermMaterialsUpdate, http.StatusCreated, teacherOnly},
	{apiLearning, http.MethodGet, assessmentTopicsPath, next.PermMaterialsRead, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPost, assessmentTopicsPath, next.PermMaterialsUpdate, http.StatusCreated, teacherOnly},
	{apiLearning, http.MethodDelete, assessmentTopicPathFor, next.PermMaterialsUpdate, http.StatusNoContent, teacherOnly},
}, topicFileRoutes...)

var (
	newTopic       = map[string]any{"title": newTopicTitle, "subject_id": next.SubjectMathID}
	newFile        = map[string]any{"file_name": "tema.pdf", "file_type": "application/pdf", "file_size_bytes": 1024}
	fileUploaded   = map[string]any{"file_type": "application/pdf", "file_size_bytes": 1024}
	seededSections = map[string]any{"section_ids": []string{next.BookSectionFractionsID}}
	// linkedTopicID es el tema de la última ruta que se armó: enlazarlo lo pide en el cuerpo.
	linkedTopicID string
)

// dropTopics borra al acabar los temas de estas pruebas, sus etiquetas y sus avisos: otras cuentan los sembrados.
func dropTopics(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		db := roleflow.Get().DB
		require.NoError(t, db.Exec(`DELETE FROM notifications.notifications WHERE resource_id IN (SELECT id FROM content.materials WHERE title LIKE ?)`, newTopicTitle+"%").Error)
		require.NoError(t, db.Exec(`DELETE FROM content.user_material_tags WHERE material_id IN (SELECT id FROM content.materials WHERE title LIKE ?)`, newTopicTitle+"%").Error)
		require.NoError(t, db.Exec(`DELETE FROM content.materials WHERE title LIKE ?`, newTopicTitle+"%").Error)
	})
}

// ownTopic crea, con la sesión real de la docente, un tema con una sección del libro sembrado.
func ownTopic(t *testing.T, bearer string) string {
	t.Helper()
	dropTopics(t)
	id := learningJSON(t, http.MethodPost, topicsPath, bearer, newTopic, http.StatusCreated)["id"].(string)
	learningJSON(t, http.MethodPost, strings.Replace(topicSectionsPath, ":id", id, 1), bearer, seededSections, http.StatusOK)
	return id
}

// teacherTopicPath pone en la ruta un tema propio con lo que pide: publicado para importarlo, con un
// archivo para los suyos y enlazado a una evaluación para quitarlo de ella. Con la ruta de otra
// ficha, false.
func teacherTopicPath(t *testing.T, r route, bearer string) (string, bool) {
	t.Helper()
	if !strings.HasPrefix(r.Path, topicsPath) {
		return "", false
	}
	id := ownTopic(t, bearer)
	path := strings.NewReplacer(":id", id, ":section_id", next.BookSectionFractionsID).Replace(r.Path)
	switch {
	case r.Path == topicImportPath:
		learningJSON(t, http.MethodPut, topicsPath+"/"+id, bearer, map[string]any{"is_public": true}, http.StatusOK)
	case strings.Contains(path, ":file_id"):
		files := topicsPath + "/" + id + "/files"
		fileID := learningJSON(t, http.MethodPost, files, bearer, newFile, http.StatusCreated)["file_id"].(string)
		learningJSON(t, http.MethodPost, files+"/"+fileID+"/upload-complete", bearer, fileUploaded, http.StatusOK)
		path = strings.Replace(path, ":file_id", fileID, 1)
	case strings.Contains(path, ":assessment_id"):
		assessmentID, _ := ownAssessment(t, bearer)
		linkedTopicID = id
		path = strings.Replace(path, ":assessment_id", assessmentID, 1)
		if r.Path == assessmentTopicPathFor {
			learningJSON(t, http.MethodPost, strings.TrimSuffix(path, "/"+id), bearer, map[string]any{"material_id": id}, http.StatusCreated)
		}
	}
	return path, true
}

func teacherTopicBody(r route) (any, bool) {
	if !strings.HasPrefix(r.Path, topicsPath) {
		return nil, false
	}
	if r.Method == http.MethodGet || r.Method == http.MethodDelete || r.Path == topicImportPath {
		return nil, true
	}
	return map[string]any{
		topicsPath: newTopic, topicPathByID: map[string]any{"title": newTopicTitle + " (editado)"},
		topicTagsPath: map[string]any{"tags": []string{"mía"}}, topicSectionsPath: seededSections,
		topicAssignmentsPath: toOfferings(next.OfferingMathID), assessmentTopicsPath: map[string]any{"material_id": linkedTopicID},
		topicFilesPath: newFile, topicFileCompletePath: fileUploaded,
	}[r.Path], true
}

// TestTeacherWritesHerTopic: con su sesión real, prof.martinez crea un tema, le pone una sección, la
// abre, lo edita y lo borra. Repetir el envío no crea otro, y solo usa materias que dicta.
func TestTeacherWritesHerTopic(t *testing.T) {
	dropTopics(t)
	bearer, db := teacherSession(t).AccessToken, roleflow.Get().DB
	id := uuid.NewString()
	sent := map[string]any{"id": id, "title": newTopicTitle, "subject_id": next.SubjectMathID, "description": "Con texto"}
	for range 2 {
		got := learningJSON(t, http.MethodPost, topicsPath, bearer, sent, http.StatusCreated)
		require.Equal(t, []any{id, newTopicTitle, next.SubjectMathID, next.UnitFifthAID, false, "draft"},
			[]any{got["id"], got["title"], got["subject_id"], got["academic_unit_id"], got["is_public"], got["status"]})
	}
	path := topicsPath + "/" + id

	untaught := uuid.NewString() // la semilla no tiene en San Ignacio ninguna materia que ella no dicte
	require.NoError(t, db.Exec(`INSERT INTO academic.subjects (id, school_id, name, is_active, created_at, updated_at) VALUES (?, ?, 'Historia de next_line_routes', true, now(), now())`, untaught, next.SchoolSanIgnacioID).Error)
	t.Cleanup(func() { require.NoError(t, db.Exec(`DELETE FROM academic.subjects WHERE id = ?`, untaught).Error) })
	for what, c := range map[string]struct {
		body   map[string]any
		fields []any
	}{
		"sin nada":                {map[string]any{}, []any{map[string]any{"field": "title", "rule": "required"}, map[string]any{"field": "subject_id", "rule": "required"}}},
		"materia de otra escuela": {map[string]any{"title": newTopicTitle, "subject_id": next.SubjectEnglishA2ID}, []any{map[string]any{"field": "subject_id", "rule": "exists"}}},
		"materia que no dicta":    {map[string]any{"title": newTopicTitle, "subject_id": untaught}, []any{map[string]any{"field": "subject_id", "rule": "teaches"}}},
	} {
		bad := learningJSON(t, http.MethodPost, topicsPath, bearer, c.body, http.StatusBadRequest)
		require.Equal(t, []any{"VALIDATION_FAILED", c.fields}, []any{bad["code"], bad["fields"]}, what)
	}

	learningJSON(t, http.MethodPost, path+"/sections", bearer, seededSections, http.StatusOK)
	url := learningJSON(t, http.MethodGet, path+"/sections/"+next.BookSectionFractionsID+"/download-url", bearer, nil, http.StatusOK)["url"].(string)
	require.Contains(t, url, next.BookObjectKey(next.BookFractionsID), "la dirección es la del PDF del libro")

	got := learningJSON(t, http.MethodPut, path, bearer, map[string]any{"title": newTopicTitle + " 2", "description": "", "status": "ready"}, http.StatusOK)
	require.Equal(t, []any{newTopicTitle + " 2", "draft", next.SubjectMathID}, []any{got["title"], got["status"], got["subject_id"]})
	require.NotContains(t, got, "description")

	learningJSON(t, http.MethodDelete, path, bearer, nil, http.StatusNoContent)
	require.Equal(t, "MATERIAL_NOT_FOUND", learningJSON(t, http.MethodGet, path, bearer, nil, http.StatusNotFound)["code"])
	var links int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM content.material_section WHERE material_id = ?`, id).Scan(&links).Error)
	require.Zero(t, links, "borrarlo suelta sus secciones")
}

// TestSeededTopics: «Fracciones equivalentes» trae sus dos secciones, de dos docentes y en orden, y
// «Repaso de fracciones», sin ninguna, no se puede publicar.
func TestSeededTopics(t *testing.T) {
	bearer := teacherSession(t).AccessToken
	got := [][]any{}
	for _, item := range learningJSON(t, http.MethodGet, topicsPath+"/"+next.MaterialFractionsID, bearer, nil, http.StatusOK)["sections"].([]any) {
		s := item.(map[string]any)
		got = append(got, []any{s["id"], s["author_name"], s["sort_order"]})
	}
	require.Equal(t, [][]any{{next.BookSectionFractionsID, "Maria Martinez", 1.0}, {next.BookSectionExercisesID, "Pedro Gonzalez", 2.0}}, got)
	empty := learningJSON(t, http.MethodPut, topicsPath+"/"+next.MaterialUnassignedFractionsID, bearer, map[string]any{"is_public": true}, http.StatusConflict)
	require.Equal(t, "MATERIAL_NOT_PUBLISHABLE", empty["code"])
}

// TestTopicFilesOfAnotherSchool: las cuatro rutas de archivo siguen vivas hasta la AR-06.18. Con su
// sesión en San Ignacio, prof.martinez no llega al archivo de un tema de la Academia, ni de otra
// persona ni suyo.
func TestTopicFilesOfAnotherSchool(t *testing.T) {
	dropTopics(t)
	bearer, db := teacherSession(t).AccessToken, roleflow.Get().DB
	for whose, owner := range map[string]string{"de otra persona": next.SuperUserID, "suyo": next.TeacherUserID} {
		id, fileID := uuid.NewString(), uuid.NewString()
		require.NoError(t, db.Exec(`INSERT INTO content.materials (id, school_id, uploaded_by_user_id, subject_id, title, status, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, 'ready', now(), now())`, id, next.SchoolAcademyID, owner, next.SubjectEnglishA2ID, newTopicTitle).Error)
		require.NoError(t, db.Exec(`INSERT INTO content.material_file (id, material_id, file_url, file_name, file_type, file_size_bytes, created_at)
			VALUES (?, ?, ?, 'tema.pdf', 'application/pdf', 1024, now())`, fileID, id, next.MaterialFileKey(id, fileID)).Error)
		for _, r := range topicFileRoutes {
			t.Run(r.Method+" "+r.Path+" "+whose, func(t *testing.T) {
				body, _ := teacherTopicBody(r)
				path := strings.NewReplacer(":id", id, ":file_id", fileID).Replace(r.Path)
				require.Equal(t, "MATERIAL_NOT_FOUND", learningJSON(t, r.Method, path, bearer, body, http.StatusNotFound)["code"])
			})
		}
		var files int64
		require.NoError(t, db.Raw(`SELECT count(*) FROM content.material_file WHERE material_id = ?`, id).Scan(&files).Error)
		require.EqualValues(t, 1, files, "el archivo sigue, y no nace otro")
	}
}
