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

// Las rutas con las que el docente sube un libro (AR-06.11), lo lee, lo comparte y lo borra (AR-06.11b).
const (
	booksPath              = "/api/v1/books"
	bookPathByID           = "/api/v1/books/:id"
	bookDownloadURLPath    = "/api/v1/books/:id/download-url"
	bookVisibilityPath     = "/api/v1/books/:id/visibility"
	bookUploadURLPath      = "/api/v1/books/:id/upload-url"
	bookUploadCompletePath = "/api/v1/books/:id/upload-complete"

	newBookTitle = "Libro de next_line_routes"
)

var bookRoutes = []route{
	{apiLearning, http.MethodPost, booksPath, next.PermBooksCreate, http.StatusCreated, teacherOnly},
	{apiLearning, http.MethodPost, bookUploadURLPath, next.PermBooksCreate, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPost, bookUploadCompletePath, next.PermBooksCreate, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodGet, booksPath, next.PermBooksRead, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodGet, bookPathByID, next.PermBooksRead, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodGet, bookDownloadURLPath, next.PermBooksDownload, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPut, bookPathByID, next.PermBooksUpdate, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPut, bookVisibilityPath, next.PermBooksShare, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodDelete, bookPathByID, next.PermBooksDelete, http.StatusNoContent, teacherOnly},
}

// bookPath pone en la ruta un libro propio de la docente: pending para pedir la subida, y confirmado
// para lo demás. También para confirmar: el almacén de la suite solo firma, y con ese la API contesta
// sin mirarlo.
func bookPath(t *testing.T, r route, teacherBearer string) string {
	t.Helper()
	db := roleflow.Get().DB
	t.Cleanup(func() { require.NoError(t, db.Exec(`DELETE FROM content.books WHERE title = ?`, newBookTitle).Error) })
	if r.Path == booksPath {
		return r.Path
	}
	id := learningJSON(t, http.MethodPost, booksPath, teacherBearer, bookBody(bookRoutes[0]), http.StatusCreated)["id"].(string)
	if r.Path != bookUploadURLPath {
		require.NoError(t, db.Exec(`UPDATE content.books SET upload_status = 'confirmed' WHERE id = ?`, id).Error)
	}
	return strings.Replace(r.Path, ":id", id, 1)
}

func bookBody(r route) any {
	switch r.Path {
	case booksPath, bookPathByID:
		return map[string]any{"title": newBookTitle}
	case bookVisibilityPath:
		return map[string]any{"is_shared": true}
	case bookUploadURLPath:
		return map[string]any{"file_name": "libro.pdf", "content_type": "application/pdf", "file_size_bytes": 1024}
	}
	return nil
}

// TestSeededBook: el libro de prof.martinez sale en la lista de los dos docentes de San Ignacio, y no
// en la de la Academia, donde ella también enseña.
func TestSeededBook(t *testing.T) {
	ids := func(bearer string) []string {
		out := []string{}
		for _, b := range learningJSON(t, http.MethodGet, booksPath, bearer, nil, http.StatusOK)["books"].([]any) {
			out = append(out, b.(map[string]any)["id"].(string))
		}
		return out
	}
	owner := teacherSession(t).AccessToken
	other := exchange(t, next.NonOwnerTeacherEmail).AccessToken
	status, raw := roleflow.SwitchSubject(t, roleflow.Get().Server, owner, "", next.SchoolAcademyID, next.UnitClassMondayID)
	require.Equalf(t, http.StatusOK, status, "%s", raw)

	require.Equal(t, []string{next.BookFractionsID}, ids(owner))
	require.Equal(t, []string{next.BookFractionsID}, ids(other))
	require.Empty(t, ids(parseSession(t, raw).AccessToken))

	seeded := booksPath + "/" + next.BookFractionsID
	require.Equal(t, true, learningJSON(t, http.MethodGet, seeded, owner, nil, http.StatusOK)["can_edit"])
	require.Equal(t, false, learningJSON(t, http.MethodGet, seeded, other, nil, http.StatusOK)["can_edit"])
	require.Equal(t, "BOOK_FORBIDDEN", learningJSON(t, http.MethodDelete, seeded, other, nil, http.StatusForbidden)["code"])
	url := learningJSON(t, http.MethodGet, seeded+"/download-url", other, nil, http.StatusOK)["url"].(string)
	require.True(t, strings.Contains(url, next.BookObjectKey(next.BookFractionsID)), "la dirección no es la del PDF sembrado")
}
