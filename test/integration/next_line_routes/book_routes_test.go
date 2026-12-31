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

// Las rutas con las que el docente sube un libro (AR-06.11).
const (
	booksPath              = "/api/v1/books"
	bookUploadURLPath      = "/api/v1/books/:id/upload-url"
	bookUploadCompletePath = "/api/v1/books/:id/upload-complete"

	newBookTitle = "Libro de next_line_routes"
)

var bookRoutes = []route{
	{apiLearning, http.MethodPost, booksPath, next.PermBooksCreate, http.StatusCreated, teacherOnly},
	{apiLearning, http.MethodPost, bookUploadURLPath, next.PermBooksCreate, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPost, bookUploadCompletePath, next.PermBooksCreate, http.StatusOK, teacherOnly},
}

// bookPath pone en la ruta un libro propio de la docente. Para confirmar, uno ya confirmado:
// el almacén de la suite solo firma, y con ese la API contesta sin mirarlo.
func bookPath(t *testing.T, r route, teacherBearer string) string {
	t.Helper()
	db := roleflow.Get().DB
	t.Cleanup(func() { require.NoError(t, db.Exec(`DELETE FROM content.books WHERE title = ?`, newBookTitle).Error) })
	if r.Path == booksPath {
		return r.Path
	}
	id := learningJSON(t, http.MethodPost, booksPath, teacherBearer, bookBody(bookRoutes[0]), http.StatusCreated)["id"].(string)
	if r.Path == bookUploadCompletePath {
		require.NoError(t, db.Exec(`UPDATE content.books SET upload_status = 'confirmed' WHERE id = ?`, id).Error)
	}
	return strings.Replace(r.Path, ":id", id, 1)
}

func bookBody(r route) any {
	switch r.Path {
	case booksPath:
		return map[string]any{"title": newBookTitle}
	case bookUploadURLPath:
		return map[string]any{"file_name": "libro.pdf", "content_type": "application/pdf", "file_size_bytes": 1024}
	}
	return nil
}
