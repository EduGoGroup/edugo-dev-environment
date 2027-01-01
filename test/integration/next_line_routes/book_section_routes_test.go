//go:build integration

package next_line_routes_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

// Las rutas de las secciones de un libro (AR-06.12).
const (
	bookSectionsPath    = "/api/v1/books/:id/sections"
	bookSectionPathByID = "/api/v1/books/:id/sections/:section_id"
)

var bookSectionRoutes = []route{
	{apiLearning, http.MethodGet, bookSectionsPath, next.PermBookSectionsRead, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPost, bookSectionsPath, next.PermBookSectionsCreate, http.StatusCreated, teacherOnly},
	{apiLearning, http.MethodGet, bookSectionPathByID, next.PermBookSectionsRead, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodPut, bookSectionPathByID, next.PermBookSectionsUpdate, http.StatusOK, teacherOnly},
	{apiLearning, http.MethodDelete, bookSectionPathByID, next.PermBookSectionsDelete, http.StatusNoContent, teacherOnly},
}

var newSection = map[string]any{"name": "Sección de next_line_routes", "page_from": 1, "page_to": 1, "page_count": 2}

// bookSectionPath pone en la ruta un libro propio de la docente, con una sección suya. Se va con él.
func bookSectionPath(t *testing.T, r route, teacherBearer string) string {
	t.Helper()
	path := bookPath(t, r, teacherBearer)
	if r.Path == bookSectionsPath {
		return path
	}
	list := strings.TrimSuffix(path, "/:section_id")
	id := learningJSON(t, http.MethodPost, list, teacherBearer, newSection, http.StatusCreated)["id"].(string)
	return list + "/" + id
}

// TestSeededBookSections: prof.gonzalez lee las dos secciones del libro sembrado, con sus autores, y
// solo puede cambiar la suya.
func TestSeededBookSections(t *testing.T) {
	bearer := exchange(t, next.NonOwnerTeacherEmail).AccessToken
	list := strings.Replace(bookSectionsPath, ":id", next.BookFractionsID, 1)
	got := [][]any{}
	for _, item := range learningJSON(t, http.MethodGet, list, bearer, nil, http.StatusOK)["sections"].([]any) {
		s := item.(map[string]any)
		got = append(got, []any{s["id"], s["author_name"], s["page_from"], s["page_to"], s["can_edit"]})
	}
	require.Equal(t, [][]any{
		{next.BookSectionFractionsID, "Maria Martinez", 1.0, 2.0, false},
		{next.BookSectionExercisesID, "Pedro Gonzalez", 2.0, 2.0, true},
	}, got)
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		out := learningJSON(t, method, list+"/"+next.BookSectionFractionsID, bearer, map[string]any{}, http.StatusForbidden)
		require.Equal(t, "SECTION_FORBIDDEN", out["code"])
	}
	// Un cambio vacío pasa por la misma puerta y deja la semilla como estaba.
	learningJSON(t, http.MethodPut, list+"/"+next.BookSectionExercisesID, bearer, map[string]any{}, http.StatusOK)
}
