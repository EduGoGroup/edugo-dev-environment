//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

const (
	unitByIDPath    = unitsPath + "/:id"
	unitRestorePath = unitsPath + "/:id/restore"
)

var unitSeq atomic.Uint64

// unitRoutes son las cinco rutas de escritura y lectura por id de unidades
// (HU-04.2). GET /api/v1/units ya entra en schoolAdminRoutes.
var unitRoutes = []route{
	{apiAcademic, http.MethodGet, unitByIDPath, next.PermUnitsRead, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodPost, unitsPath, next.PermUnitsCreate, http.StatusCreated, schoolAdminOnly},
	{apiAcademic, http.MethodPut, unitByIDPath, next.PermUnitsUpdate, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodDelete, unitByIDPath, next.PermUnitsDelete, http.StatusNoContent, schoolAdminOnly},
	{apiAcademic, http.MethodPost, unitRestorePath, next.PermUnitsUpdate, http.StatusOK, schoolAdminOnly},
}

func init() {
	bundleExpectations[next.ScreenUnitsListKey] = screenExpectation{
		slotKeys: []string{"rendering", "title", "page_title", "api_prefix", "api_base_path", "items_key", "total_key", "pagination", "columns"},
		slotValues: map[string]string{
			"api_prefix": `"academic"`,
			"items_key":  `"units"`,
			"total_key":  `"total"`,
			"pagination": `{"page_param": "page", "size_param": "limit", "size": 20}`,
		},
		apiBasePath:   next.UnitsAPIBasePath,
		actionsPrefix: "academic.units.",
	}
	bundleExpectations[next.ScreenUnitsFormKey] = screenExpectation{
		slotKeys: []string{"rendering", "title", "page_title", "edit_title", "write_mode", "api_prefix", "api_base_path", "item_path", "always_send", "fields", "texts", "errors", "actions"},
		slotValues: map[string]string{
			"api_prefix":  `"academic"`,
			"write_mode":  `"direct"`,
			"item_path":   `"/{id}"`,
			"always_send": `["parent_unit_id"]`,
		},
		apiBasePath:   next.UnitsAPIBasePath,
		actionsPrefix: "academic.units.",
	}
}

func nextZZCode() (name, code string) {
	n := unitSeq.Add(1)
	return fmt.Sprintf("ZZ Unidad %d", n), fmt.Sprintf("ZZ-%d", n)
}

func createZZUnit(t *testing.T, adminBearer string) string {
	t.Helper()
	name, code := nextZZCode()
	status, raw := call(t, academic(t), http.MethodPost, unitsPath, adminBearer, map[string]any{
		"display_name":   name,
		"code":           code,
		"type":           "class",
		"parent_unit_id": next.UnitSanIgnacioRootID,
	})
	require.Equalf(t, http.StatusCreated, status, "crear unidad %s: %s", code, raw)
	var out struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
	require.NotEmpty(t, out.ID, "unidad sin id: %s", raw)
	t.Cleanup(func() { deleteUnitIfAlive(t, adminBearer, out.ID) })
	return out.ID
}

func deleteUnitIfAlive(t *testing.T, adminBearer, id string) {
	t.Helper()
	status, raw := call(t, academic(t), http.MethodDelete, unitsPath+"/"+id, adminBearer, nil)
	if status != http.StatusNoContent && status != http.StatusNotFound {
		t.Errorf("limpiar unidad %s: status=%d body=%s", id, status, raw)
	}
	// Higiene (D12): DELETE HTTP hace soft delete (deleted_at) dejando
	// is_active = true, y FindSchoolAcademicUnits en edugo-api-identity
	// (internal/infra/postgres/user/repository.go:235-240) no filtra
	// deleted_at IS NULL. Se borra la fila de prueba físicamente para no
	// contaminar TestSchoolAdminIdentityRoutes.
	if err := roleflow.Get().DB.Exec("DELETE FROM academic.academic_units WHERE id = ?", id).Error; err != nil {
		t.Errorf("borrar físicamente unidad de prueba %s: %v", id, err)
	}
}

func cleanupZZUnits(t *testing.T, adminBearer string) {
	t.Helper()
	status, raw := call(t, academic(t), http.MethodGet, unitsPath+"?page=1&limit=100", adminBearer, nil)
	if status != http.StatusOK {
		t.Errorf("listar unidades para limpiar ZZ: status=%d body=%s", status, raw)
		return
	}
	var out struct {
		Units []struct {
			ID   string `json:"id"`
			Code string `json:"code"`
		} `json:"units"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Errorf("parsear unidades para limpiar ZZ: %v", err)
		return
	}
	for _, u := range out.Units {
		if strings.HasPrefix(u.Code, "ZZ-") {
			deleteUnitIfAlive(t, adminBearer, u.ID)
		}
	}
	if err := roleflow.Get().DB.Exec(
		"DELETE FROM academic.academic_units WHERE school_id = ? AND code LIKE 'ZZ-%'",
		next.SchoolSanIgnacioID,
	).Error; err != nil {
		t.Errorf("borrar físicamente unidades ZZ residuales: %v", err)
	}
}

// unitConcretePath resuelve :id de las rutas de unidades usando una sesión
// propia del directivo y limpia las unidades ZZ al terminar cada subtest.
func unitConcretePath(t *testing.T, r route) string {
	t.Helper()
	if !strings.Contains(r.Path, ":id") {
		if r.Method == http.MethodPost && r.Path == unitsPath {
			adminBearer := schoolAdminSession(t).AccessToken
			t.Cleanup(func() { cleanupZZUnits(t, adminBearer) })
		}
		return r.Path
	}
	adminBearer := schoolAdminSession(t).AccessToken
	id := createZZUnit(t, adminBearer)
	if r.Path == unitRestorePath {
		status, raw := call(t, academic(t), http.MethodDelete, unitsPath+"/"+id, adminBearer, nil)
		require.Equalf(t, http.StatusNoContent, status, "retirar antes de restaurar: %s", raw)
	}
	return strings.Replace(r.Path, ":id", id, 1)
}

// unitBody devuelve el cuerpo JSON que requieren POST y PUT de unidades.
func unitBody(r route) (any, bool) {
	switch {
	case r.API != apiAcademic:
		return nil, false
	case r.Method == http.MethodPost && r.Path == unitsPath:
		name, code := nextZZCode()
		return map[string]any{
			"display_name":   name,
			"code":           code,
			"type":           "class",
			"parent_unit_id": next.UnitSanIgnacioRootID,
		}, true
	case r.Method == http.MethodPut && r.Path == unitByIDPath:
		name, _ := nextZZCode()
		return map[string]any{
			"display_name":   name + " editada",
			"parent_unit_id": next.UnitSanIgnacioRootID,
		}, true
	default:
		return nil, false
	}
}

// TestUnitsLifecycleAndParentName comprueba el borde de la ficha (HU-04.2):
// el GET tras crear la encuentra con parent_unit_name, la lista también lo
// trae, el GET relee lo que cambió el PUT, tras retirar responde 404 y tras
// restaurar la vuelve a encontrar (CA-04.E.escritura).
func TestUnitsLifecycleAndParentName(t *testing.T) {
	admin := schoolAdminSession(t)
	id := createZZUnit(t, admin.AccessToken)

	status, raw := call(t, academic(t), http.MethodGet, unitsPath+"/"+id, admin.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "GET unidad recién creada: %s", raw)
	var item struct {
		ID             string `json:"id"`
		ParentUnitName string `json:"parent_unit_name"`
	}
	require.NoError(t, json.Unmarshal(raw, &item), "%s", raw)
	require.Equal(t, id, item.ID)
	require.Equal(t, "Colegio San Ignacio", item.ParentUnitName)

	status, raw = call(t, academic(t), http.MethodGet, unitsPath+"?page=1&limit=100", admin.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "GET lista de unidades: %s", raw)
	var list struct {
		Units []struct {
			ID             string `json:"id"`
			ParentUnitName string `json:"parent_unit_name"`
		} `json:"units"`
	}
	require.NoError(t, json.Unmarshal(raw, &list), "%s", raw)
	var found bool
	for _, u := range list.Units {
		if u.ID == id {
			found = true
			require.Equal(t, "Colegio San Ignacio", u.ParentUnitName)
		}
	}
	require.True(t, found, "la unidad recién creada no apareció en la lista")

	// CA-04.E.escritura: el PUT deja su cambio y el GET lo confirma, con el
	// padre en su sitio.
	const renamed = "ZZ Unidad renombrada"
	status, raw = call(t, academic(t), http.MethodPut, unitsPath+"/"+id, admin.AccessToken, map[string]any{
		"display_name":   renamed,
		"parent_unit_id": next.UnitSanIgnacioRootID,
	})
	require.Equalf(t, http.StatusOK, status, "PUT unidad: %s", raw)
	edited := getUnit(t, admin.AccessToken, id, http.StatusOK)
	require.Equal(t, renamed, edited.DisplayName)
	require.Equal(t, next.UnitSanIgnacioRootID, edited.ParentUnitID)

	status, raw = call(t, academic(t), http.MethodDelete, unitsPath+"/"+id, admin.AccessToken, nil)
	require.Equalf(t, http.StatusNoContent, status, "DELETE unidad: %s", raw)
	getUnit(t, admin.AccessToken, id, http.StatusNotFound)

	// Restaurar la devuelve: el GET vuelve a encontrarla con su nombre y su padre.
	status, raw = call(t, academic(t), http.MethodPost, unitsPath+"/"+id+"/restore", admin.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "restaurar unidad: %s", raw)
	restored := getUnit(t, admin.AccessToken, id, http.StatusOK)
	require.Equal(t, renamed, restored.DisplayName)
	require.Equal(t, next.UnitSanIgnacioRootID, restored.ParentUnitID)
}

// unitView es lo que la prueba relee de una unidad.
type unitView struct {
	ID           string `json:"id"`
	DisplayName  string `json:"display_name"`
	ParentUnitID string `json:"parent_unit_id"`
}

// getUnit pide la unidad y exige el status dado; con 200 devuelve lo leído.
func getUnit(t *testing.T, bearer, id string, want int) unitView {
	t.Helper()
	status, raw := call(t, academic(t), http.MethodGet, unitsPath+"/"+id, bearer, nil)
	require.Equalf(t, want, status, "GET unidad %s: %s", id, raw)
	var out unitView
	if want == http.StatusOK {
		require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
	}
	return out
}
