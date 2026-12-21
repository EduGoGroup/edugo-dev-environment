//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/entities"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

const (
	membershipsPath    = next.MembershipsAPIBasePath
	membershipByIDPath = membershipsPath + "/:id"
	memberExpirePath   = membershipByIDPath + "/expire"
	unknownUnitID      = "ac000000-0000-0000-0000-0000000000ff"
)

// memberRoutes son las rutas de los miembros (HU-04.5): solo el directivo lee y
// mueve; borrar y dar de baja no los concede la línea a nadie (R-182).
var memberRoutes = []route{
	{apiAcademic, http.MethodGet, membershipsPath, next.PermMembershipsRead, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodGet, membershipByIDPath, next.PermMembershipsRead, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodPut, membershipByIDPath, next.PermMembershipsUpdate, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodDelete, membershipByIDPath, "academic.memberships.delete", http.StatusOK, nil},
	{apiAcademic, http.MethodPost, memberExpirePath, "academic.memberships.revoke", http.StatusOK, nil},
}

func init() {
	bundleExpectations[next.ScreenMembershipsListKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "title", "page_title", "api_prefix", "api_base_path",
			"pagination", "items_key", "total_key", "empty_state_title",
			"empty_state_description", "columns", "unit_filter", "actions",
		},
		slotValues: map[string]string{
			"api_prefix": `"academic"`,
			"pagination": `{"page_param": "page", "size_param": "limit", "size": 20}`,
			"items_key":  `"memberships"`,
			"total_key":  `"total"`,
		},
		apiBasePath: next.MembershipsAPIBasePath,
	}
	bundleExpectations[next.ScreenMembershipsFormKey] = screenExpectation{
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
		apiBasePath:   next.MembershipsAPIBasePath,
		actionsPrefix: "academic.memberships.",
	}
}

// memberConcretePath usa a Mateo, un alumno de relleno de 5to A.
func memberConcretePath(r route) string {
	return strings.Replace(r.Path, ":id", next.MembershipFillerMateoID, 1)
}

// memberBody deja a Mateo donde está: la tabla no cambia ninguna fila.
func memberBody(r route) (any, bool) {
	if r.API != apiAcademic || r.Method != http.MethodPut || r.Path != membershipByIDPath {
		return nil, false
	}
	return map[string]any{"academic_unit_id": next.UnitFifthAID}, true
}

type memberView struct {
	ID               string  `json:"id"`
	FullName         string  `json:"full_name"`
	DisplayName      string  `json:"display_name"`
	RoleKey          string  `json:"role_key"`
	AcademicUnitID   *string `json:"academic_unit_id"`
	AcademicUnitName string  `json:"academic_unit_name"`
	CreatedAt        string  `json:"created_at"`
	UpdatedAt        string  `json:"updated_at"`
}

// memberRow es lo que la BD guarda de una membresía.
type memberRow struct {
	Unit   *string
	Type   string
	Status string
}

func memberInDB(t *testing.T, id string) memberRow {
	t.Helper()
	var row memberRow
	require.NoError(t, roleflow.Get().DB.Raw(
		`SELECT m.academic_unit_id::text AS unit, m.invitation_type_id::text AS type, m.status
		   FROM academic.memberships m WHERE m.id = ?`, id,
	).Scan(&row).Error)
	return row
}

func listMembers(t *testing.T, bearer, query string) map[string]memberView {
	t.Helper()
	status, raw := call(t, academic(t), http.MethodGet, membershipsPath+"?page=1&limit=20"+query, bearer, nil)
	require.Equalf(t, http.StatusOK, status, "GET miembros%s: %s", query, raw)
	var out struct {
		Memberships []memberView `json:"memberships"`
		Total       int          `json:"total"`
	}
	require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
	require.Len(t, out.Memberships, out.Total)
	byID := make(map[string]memberView, out.Total)
	for _, m := range out.Memberships {
		byID[m.ID] = m
	}
	return byID
}

func requireMemberRefused(t *testing.T, bearer, member, unit string, want int, code string) {
	t.Helper()
	before := memberInDB(t, member)
	status, raw := call(t, academic(t), http.MethodPut, membershipsPath+"/"+member, bearer,
		map[string]any{"academic_unit_id": unit})
	require.Equalf(t, want, status, "%s", raw)
	var out struct {
		Code string `json:"code"`
	}
	require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
	require.Equal(t, code, out.Code)
	require.Equal(t, before, memberInDB(t, member), "un rechazo no escribe")
}

// TestSchoolAdminMembers recorre a los miembros como los ve el directivo: la
// lista de la escuela con la unidad por su nombre y las fechas en UTC (bug
// 0219), el filtro por unidad sin unidad en el token, mover a Mateo (y
// reponerlo) sin tocar su rol, y los dos rechazos del formulario.
func TestSchoolAdminMembers(t *testing.T) {
	bearer := schoolAdminSession(t).AccessToken

	all := listMembers(t, bearer, "")
	require.Len(t, all, 9, "los nueve de San Ignacio: dos directivas, dos docentes y cinco alumnos")
	mateo := all[next.MembershipFillerMateoID]
	require.Equal(t, "Mateo Silva", mateo.FullName)
	require.Equal(t, "Estudiante", mateo.DisplayName)
	require.Equal(t, "5to A", mateo.AcademicUnitName)
	for id, m := range all {
		require.Truef(t, strings.HasSuffix(m.CreatedAt, "Z") && strings.HasSuffix(m.UpdatedAt, "Z"),
			"%s: fechas sin Z: %q, %q", id, m.CreatedAt, m.UpdatedAt)
	}
	admin := all[next.MembershipSchoolAdminSanIgnacioID]
	require.Equal(t, "Administrador", admin.DisplayName)
	require.Nil(t, admin.AcademicUnitID)
	require.Empty(t, admin.AcademicUnitName)

	require.Len(t, listMembers(t, bearer, "&academic_unit_id="+next.UnitFifthAID), 7)
	require.Empty(t, listMembers(t, bearer, "&academic_unit_id="+next.UnitSanIgnacioRootID))

	// Mover a Mateo cambia su unidad y nada más; al terminar vuelve a 5to A.
	before := memberInDB(t, next.MembershipFillerMateoID)
	move := func(unit string) {
		t.Helper()
		status, raw := call(t, academic(t), http.MethodPut, membershipsPath+"/"+next.MembershipFillerMateoID,
			bearer, map[string]any{"academic_unit_id": unit})
		require.Equalf(t, http.StatusOK, status, "mover a Mateo: %s", raw)
		after := memberInDB(t, next.MembershipFillerMateoID)
		require.NotNil(t, after.Unit)
		require.Equal(t, unit, *after.Unit)
		require.Equal(t, before.Type, after.Type, "mover no toca el rol")
		require.Equal(t, before.Status, after.Status)
	}
	t.Cleanup(func() {
		require.NoError(t, roleflow.Get().DB.Exec(
			"UPDATE academic.memberships SET academic_unit_id = ? WHERE id = ?",
			next.UnitFifthAID, next.MembershipFillerMateoID).Error)
	})
	move(next.UnitSanIgnacioRootID)
	require.Len(t, listMembers(t, bearer, "&academic_unit_id="+next.UnitSanIgnacioRootID), 1)
	move(next.UnitFifthAID)

	requireMemberRefused(t, bearer, next.MembershipFillerMateoID, unknownUnitID,
		http.StatusNotFound, "UNIT_NOT_FOUND")
	requireMemberRefused(t, bearer, next.MembershipSchoolAdminSanIgnacioID, next.UnitFifthAID,
		http.StatusConflict, "MEMBERSHIP_IS_YOURS")
}

// TestSchoolAdminOnlyMoves: mover no autoriza a dar de baja (R-182), reactivar ni
// cambiar el rol (R-183). Con su sesión de verdad, el directivo recibe 403 en
// cada una, sobre un alumno y sobre su propia membresía, y nada cambia en la base.
func TestSchoolAdminOnlyMoves(t *testing.T) {
	bearer := schoolAdminSession(t).AccessToken
	for _, member := range []string{next.MembershipFillerMateoID, next.MembershipSchoolAdminSanIgnacioID} {
		before := memberInDB(t, member)
		status, raw := call(t, academic(t), http.MethodPost, membershipsPath+"/"+member+"/expire", bearer, nil)
		require.Equalf(t, http.StatusForbidden, status, "expire: %s", raw)
		for _, body := range []map[string]any{
			{"is_active": false},
			{"is_active": true},
			{"role_key": "teacher"},
			{"academic_unit_id": next.UnitFifthAID, "role_key": "teacher"},
		} {
			status, raw = call(t, academic(t), http.MethodPut, membershipsPath+"/"+member, bearer, body)
			require.Equalf(t, http.StatusForbidden, status, "PUT %v: %s", body, raw)
		}
		require.Equal(t, before, memberInDB(t, member), "un rechazo no escribe")
	}
}

// TestMembersNeedAUnitWithoutBrowseUnits: sin unidad en el token y sin
// `context.browse_units`, la lista de miembros responde 428 (ADR 0054).
func TestMembersNeedAUnitWithoutBrowseUnits(t *testing.T) {
	db := roleflow.Get().DB
	var grant entities.RoleGrant
	require.NoError(t, db.Where("role_id = ? AND pattern = ?", next.RoleSchoolAdminID, next.PermContextBrowseUnits).
		First(&grant).Error)
	require.NoError(t, db.Delete(&grant).Error)
	t.Cleanup(func() { require.NoError(t, db.Create(&grant).Error) })

	admin := exchange(t, next.SchoolAdminEmail)
	require.NotContains(t, admin.ActiveContext.Grants.Allow, next.PermContextBrowseUnits)
	status, raw := call(t, academic(t), http.MethodGet, membershipsPath, admin.AccessToken, nil)
	requireNoActiveUnit(t, "directivo sin context.browse_units", status, raw)
}
