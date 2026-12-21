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

var periodSeq atomic.Uint64

func init() {
	bundleExpectations[next.ScreenPeriodsListKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "title", "page_title", "api_prefix", "api_base_path",
			"pagination", "items_key", "empty_state_title", "empty_state_description",
			"columns", "actions",
		},
		slotValues: map[string]string{
			"api_prefix": `"academic"`,
			"pagination": `"none"`,
			"items_key":  `"periods"`,
		},
		apiBasePath:   next.PeriodsAPIBasePath,
		actionsPrefix: "academic.periods.",
	}
	bundleExpectations[next.ScreenPeriodFormKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "title", "page_title", "edit_title", "write_mode",
			"always_send", "api_prefix", "api_base_path", "item_path",
			"fields", "texts", "errors", "actions",
		},
		slotValues: map[string]string{
			"api_prefix":  `"academic"`,
			"write_mode":  `"direct"`,
			"always_send": `[]`,
			"item_path":   `"/{id}"`,
		},
		apiBasePath:   next.PeriodsAPIBasePath,
		actionsPrefix: "academic.periods.",
	}
}

func nextZZPeriodName() string {
	return fmt.Sprintf("ZZ Período %d", periodSeq.Add(1))
}

func createZZPeriod(t *testing.T, adminBearer, unitID string) string {
	t.Helper()
	name := nextZZPeriodName()
	status, raw := call(t, academic(t), http.MethodPost, periodsPath, adminBearer, map[string]any{
		"name":             name,
		"type":             "semester",
		"academic_year":    2027,
		"start_date":       "2027-03-01",
		"end_date":         "2027-07-31",
		"academic_unit_id": unitID,
	})
	require.Equalf(t, http.StatusCreated, status, "crear período %s: %s", name, raw)
	var out struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
	require.NotEmpty(t, out.ID, "período sin id: %s", raw)
	t.Cleanup(func() { cleanupZZPeriodByID(t, out.ID) })
	return out.ID
}

func cleanupZZPeriodByID(t *testing.T, id string) {
	t.Helper()
	if err := roleflow.Get().DB.Exec("DELETE FROM academic.academic_periods WHERE id = ?", id).Error; err != nil {
		t.Errorf("borrar físicamente período de prueba %s: %v", id, err)
	}
}

func cleanupZZPeriods(t *testing.T) {
	t.Helper()
	if err := roleflow.Get().DB.Exec(
		"DELETE FROM academic.academic_periods WHERE school_id = ? AND name LIKE 'ZZ Período%'",
		next.SchoolSanIgnacioID,
	).Error; err != nil {
		t.Errorf("borrar físicamente períodos ZZ residuales: %v", err)
	}
}

func restoreSeededPeriodActive(t *testing.T) {
	t.Helper()
	if err := roleflow.Get().DB.Exec(
		"UPDATE academic.academic_periods SET is_active = true WHERE id = ?",
		next.PeriodSanIgnacioID,
	).Error; err != nil {
		t.Errorf("restaurar is_active del período sembrado: %v", err)
	}
}

// periodConcretePath resuelve :id de las rutas de períodos usando una sesión
// del directivo y limpia los registros ZZ al cerrar el subtest. Para `activate`
// crea el período en 5to A para no desactivar el sembrado de la raíz durante
// TestRouteTable.
func periodConcretePath(t *testing.T, r route) string {
	t.Helper()
	if !strings.Contains(r.Path, ":id") {
		if r.Method == http.MethodPost && r.Path == periodsPath {
			t.Cleanup(func() { cleanupZZPeriods(t) })
		}
		return r.Path
	}
	adminBearer := schoolAdminSession(t).AccessToken
	unitID := next.UnitSanIgnacioRootID
	if r.Path == periodActivatePath {
		unitID = next.UnitFifthAID
	}
	id := createZZPeriod(t, adminBearer, unitID)
	return strings.Replace(r.Path, ":id", id, 1)
}

// periodBody devuelve el cuerpo JSON de POST y PUT de períodos; activate va sin cuerpo.
func periodBody(r route) (any, bool) {
	switch {
	case r.API != apiAcademic:
		return nil, false
	case r.Method == http.MethodPost && r.Path == periodsPath:
		return map[string]any{
			"name":             nextZZPeriodName(),
			"type":             "semester",
			"academic_year":    2027,
			"start_date":       "2027-03-01",
			"end_date":         "2027-07-31",
			"academic_unit_id": next.UnitSanIgnacioRootID,
		}, true
	case r.Method == http.MethodPut && r.Path == periodByIDPath:
		return map[string]any{
			"name": nextZZPeriodName() + " editado",
		}, true
	case r.Method == http.MethodPost && r.Path == periodActivatePath:
		return nil, true
	default:
		return nil, false
	}
}

type periodView struct {
	ID               string `json:"id"`
	SchoolID         string `json:"school_id"`
	AcademicUnitID   string `json:"academic_unit_id"`
	AcademicUnitName string `json:"academic_unit_name"`
	Name             string `json:"name"`
	Type             string `json:"type"`
	AcademicYear     int    `json:"academic_year"`
	StartDate        string `json:"start_date"`
	EndDate          string `json:"end_date"`
	IsActive         bool   `json:"is_active"`
}

func getPeriod(t *testing.T, bearer, id string) periodView {
	t.Helper()
	status, raw := call(t, academic(t), http.MethodGet, periodsPath+"/"+id, bearer, nil)
	require.Equalf(t, http.StatusOK, status, "GET período %s: %s", id, raw)
	var out periodView
	require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
	return out
}

func countActivePeriodsInUnit(t *testing.T, schoolID, unitID string) int {
	t.Helper()
	var count int
	require.NoError(t, roleflow.Get().DB.Raw(
		"SELECT COUNT(*) FROM academic.academic_periods WHERE school_id = ? AND academic_unit_id = ? AND is_active = true",
		schoolID, unitID,
	).Scan(&count).Error)
	return count
}

// TestPeriodsLifecycleAndActiveInvariant comprueba CA-04.E.escritura, CA-04.1.escuela
// y los tres NO VERIFICADO de la HU-04.3:
// (a) fin antes del inicio devuelve 400 INVALID_DATE_RANGE en POST y PUT;
// (b) activar en otra unidad sin unidad en el token no toca el activo de la raíz;
// (c) la lista y el GET devuelven academic_unit_name.
func TestPeriodsLifecycleAndActiveInvariant(t *testing.T) {
	admin := schoolAdminSession(t)
	t.Cleanup(func() {
		cleanupZZPeriods(t)
		restoreSeededPeriodActive(t)
	})

	// (c) La lista devuelve el período sembrado con su unidad rotulada y activo.
	status, raw := call(t, academic(t), http.MethodGet, periodsPath, admin.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "GET períodos: %s", raw)
	var list struct {
		Periods []periodView `json:"periods"`
	}
	require.NoError(t, json.Unmarshal(raw, &list), "%s", raw)
	var seededFound bool
	for _, p := range list.Periods {
		if p.ID == next.PeriodSanIgnacioID {
			seededFound = true
			require.True(t, p.IsActive)
			require.Equal(t, next.UnitSanIgnacioRootID, p.AcademicUnitID)
			require.Equal(t, "Colegio San Ignacio", p.AcademicUnitName)
		}
	}
	require.True(t, seededFound, "falta el período sembrado ff…01 en %s", raw)

	// (a) Fin antes del inicio en POST responde 400 INVALID_DATE_RANGE.
	status, raw = call(t, academic(t), http.MethodPost, periodsPath, admin.AccessToken, map[string]any{
		"name":             "ZZ Período rango malo",
		"type":             "semester",
		"academic_year":    2027,
		"start_date":       "2027-08-01",
		"end_date":         "2027-07-01",
		"academic_unit_id": next.UnitSanIgnacioRootID,
	})
	require.Equalf(t, http.StatusBadRequest, status, "POST rango invertido: %s", raw)
	var errResp struct {
		Code string `json:"code"`
	}
	require.NoError(t, json.Unmarshal(raw, &errResp), "%s", raw)
	require.Equal(t, "INVALID_DATE_RANGE", errResp.Code)

	// Crear en la raíz deja una fila inactiva con los campos exactos.
	const createdName = "ZZ Período 2027"
	status, raw = call(t, academic(t), http.MethodPost, periodsPath, admin.AccessToken, map[string]any{
		"name":             createdName,
		"type":             "trimester",
		"academic_year":    2027,
		"start_date":       "2027-03-01",
		"end_date":         "2027-06-30",
		"academic_unit_id": next.UnitSanIgnacioRootID,
	})
	require.Equalf(t, http.StatusCreated, status, "POST período válido: %s", raw)
	var created periodView
	require.NoError(t, json.Unmarshal(raw, &created), "%s", raw)
	require.NotEmpty(t, created.ID)
	require.False(t, created.IsActive)
	require.Equal(t, createdName, created.Name)
	require.Equal(t, "trimester", created.Type)
	require.Equal(t, 2027, created.AcademicYear)
	require.Equal(t, "2027-03-01", created.StartDate)
	require.Equal(t, "2027-06-30", created.EndDate)
	require.Equal(t, next.UnitSanIgnacioRootID, created.AcademicUnitID)

	reloaded := getPeriod(t, admin.AccessToken, created.ID)
	require.Equal(t, createdName, reloaded.Name)
	require.Equal(t, "Colegio San Ignacio", reloaded.AcademicUnitName)
	require.False(t, reloaded.IsActive)
	require.Equal(t, 1, countActivePeriodsInUnit(t, next.SchoolSanIgnacioID, next.UnitSanIgnacioRootID))

	// (a) Fin antes del inicio en PUT también responde 400 INVALID_DATE_RANGE.
	status, raw = call(t, academic(t), http.MethodPut, periodsPath+"/"+created.ID, admin.AccessToken, map[string]any{
		"start_date": "2027-09-01",
		"end_date":   "2027-08-01",
	})
	require.Equalf(t, http.StatusBadRequest, status, "PUT rango invertido: %s", raw)
	errResp.Code = ""
	require.NoError(t, json.Unmarshal(raw, &errResp), "%s", raw)
	require.Equal(t, "INVALID_DATE_RANGE", errResp.Code)

	// Editar cambia el nombre sin tocar la unidad ni activar el período.
	const editedName = "ZZ Período 2027 editado"
	status, raw = call(t, academic(t), http.MethodPut, periodsPath+"/"+created.ID, admin.AccessToken, map[string]any{
		"name": editedName,
	})
	require.Equalf(t, http.StatusOK, status, "PUT período: %s", raw)
	reloaded = getPeriod(t, admin.AccessToken, created.ID)
	require.Equal(t, editedName, reloaded.Name)
	require.Equal(t, next.UnitSanIgnacioRootID, reloaded.AcademicUnitID)
	require.False(t, reloaded.IsActive)
	require.Equal(t, 1, countActivePeriodsInUnit(t, next.SchoolSanIgnacioID, next.UnitSanIgnacioRootID))

	// Activar deja el nuevo activo y el sembrado ff…01 inactivo (uno activo en la raíz).
	status, raw = call(t, academic(t), http.MethodPost, periodsPath+"/"+created.ID+"/activate", admin.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "activar período en la raíz: %s", raw)
	require.True(t, getPeriod(t, admin.AccessToken, created.ID).IsActive)
	require.False(t, getPeriod(t, admin.AccessToken, next.PeriodSanIgnacioID).IsActive)
	require.Equal(t, 1, countActivePeriodsInUnit(t, next.SchoolSanIgnacioID, next.UnitSanIgnacioRootID))

	// Activar de nuevo el que ya está activo responde 409 PERIOD_ALREADY_ACTIVE.
	status, raw = call(t, academic(t), http.MethodPost, periodsPath+"/"+created.ID+"/activate", admin.AccessToken, nil)
	require.Equalf(t, http.StatusConflict, status, "reactivar período activo: %s", raw)
	errResp.Code = ""
	require.NoError(t, json.Unmarshal(raw, &errResp), "%s", raw)
	require.Equal(t, "PERIOD_ALREADY_ACTIVE", errResp.Code)

	// (b) Crear y activar un período en 5to A (sin unidad en el token) no desactiva el de la raíz.
	fifthID := createZZPeriod(t, admin.AccessToken, next.UnitFifthAID)
	status, raw = call(t, academic(t), http.MethodPost, periodsPath+"/"+fifthID+"/activate", admin.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "activar período en 5to A: %s", raw)
	require.True(t, getPeriod(t, admin.AccessToken, fifthID).IsActive)
	require.True(t, getPeriod(t, admin.AccessToken, created.ID).IsActive,
		"activar en 5to A no debe desactivar el período activo de la raíz")
	require.Equal(t, 1, countActivePeriodsInUnit(t, next.SchoolSanIgnacioID, next.UnitSanIgnacioRootID))
	require.Equal(t, 1, countActivePeriodsInUnit(t, next.SchoolSanIgnacioID, next.UnitFifthAID))
}
