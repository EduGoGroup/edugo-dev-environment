//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

func init() {
	bundleExpectations[next.ScreenInvitationsListKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "title", "page_title", "api_prefix", "api_base_path", "pagination",
			"items_key", "empty_state_title", "empty_state_description", "columns", "actions",
		},
		slotValues: map[string]string{
			"api_prefix": `"academic"`,
			"pagination": `"none"`,
			"items_key":  `"invitations"`,
		},
		apiBasePath:   next.InvitationsAPIBasePath,
		actionsPrefix: next.PermInvitationsCreate,
	}
	bundleExpectations[next.ScreenInvitationFormKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "title", "page_title", "edit_title", "write_mode", "always_send", "after_create",
			"api_prefix", "api_base_path", "item_path", "fields", "texts", "errors", "actions",
		},
		slotValues: map[string]string{
			"api_prefix":   `"academic"`,
			"write_mode":   `"direct"`,
			"always_send":  `[]`,
			"after_create": `"open_item"`,
			"item_path":    `"/{id}"`,
		},
		apiBasePath:   next.InvitationsAPIBasePath,
		actionsPrefix: next.PermInvitationsRevoke,
	}
}

type invitationRow struct {
	SchoolID       string
	AcademicUnitID string
	TypeKey        string
	Label          string
	ExpiresAt      time.Time
	MaxUses        *int
	UsesCount      int
	IsActive       bool
}

func invitationRowByID(t *testing.T, id string) invitationRow {
	t.Helper()
	var rows []invitationRow
	require.NoError(t, roleflow.Get().DB.Raw(`SELECT i.school_id, i.academic_unit_id, it.key AS type_key, i.label,
			i.expires_at, i.max_uses, i.uses_count, i.is_active
		FROM academic.school_invitations i
		JOIN academic.invitation_types it ON it.id = i.invitation_type_id
		WHERE i.id = ?`, id).Scan(&rows).Error)
	require.Len(t, rows, 1)
	return rows[0]
}

// TestInvitationFormWritesInItsSchool es la prueba con dos escuelas de la
// HU-05.1: el directivo de San Ignacio crea con el cuerpo exacto del formulario
// y revoca; la directora, con la Academia elegida, no la ve, y leerla o
// revocarla da 404 sin cambiar la fila.
func TestInvitationFormWritesInItsSchool(t *testing.T) {
	t.Cleanup(func() { cleanupInvitations(t) })
	admin := schoolAdminSession(t).AccessToken
	expires := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Minute)
	status, raw := call(t, academic(t), http.MethodPost, invitationsPath, admin, map[string]any{
		"invitation_type":  next.RoleTeacher,
		"academic_unit_id": next.UnitFifthAID,
		"label":            admissionsLabel,
		"expires_at":       expires.Format("2006-01-02T15:04:05.000Z"),
		"max_uses":         1,
	})
	require.Equalf(t, http.StatusCreated, status, "%s", raw)
	var created invitationView
	require.NoError(t, json.Unmarshal(raw, &created), "%s", raw)
	require.NotEmpty(t, created.Code)

	row := invitationRowByID(t, created.ID)
	require.Equal(t, next.SchoolSanIgnacioID, row.SchoolID)
	require.Equal(t, next.UnitFifthAID, row.AcademicUnitID)
	require.Equal(t, next.RoleTeacher, row.TypeKey)
	require.Equal(t, admissionsLabel, row.Label)
	require.Truef(t, expires.Equal(row.ExpiresAt), "expires_at = %s, want %s", row.ExpiresAt, expires)
	require.NotNil(t, row.MaxUses)
	require.Equal(t, 1, *row.MaxUses)
	require.Zero(t, row.UsesCount)
	require.True(t, row.IsActive)

	item := invitationsPath + "/" + created.ID
	status, raw = roleflow.SwitchSubject(t, roleflow.Get().Server,
		exchange(t, next.TwoSchoolsAdminEmail).AccessToken, "", next.SchoolAcademyID, "")
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	other := parseSession(t, raw).AccessToken
	status, raw = call(t, academic(t), http.MethodGet, invitationsPath, other, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	require.NotContains(t, string(raw), created.ID)
	status, raw = call(t, academic(t), http.MethodGet, item, other, nil)
	requireAdmissionRefused(t, status, raw, http.StatusNotFound, "INVITATION_NOT_FOUND")
	status, raw = call(t, academic(t), http.MethodPost, item+"/revoke", other, nil)
	requireAdmissionRefused(t, status, raw, http.StatusNotFound, "INVITATION_NOT_FOUND")
	require.Equal(t, row, invitationRowByID(t, created.ID), "la otra escuela no cambia la fila")

	status, raw = call(t, academic(t), http.MethodPost, item+"/revoke", admin, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	row.IsActive = false
	require.Equal(t, row, invitationRowByID(t, created.ID))
}
