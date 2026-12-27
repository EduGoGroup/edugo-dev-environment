//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-dev-environment/test/integration/internal/roleflow"
	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

func init() {
	bundleExpectations[next.ScreenJoinRequestsListKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "title", "page_title", "api_prefix", "api_base_path", "pagination",
			"items_key", "empty_state_title", "empty_state_description", "columns",
		},
		slotValues: map[string]string{
			"api_prefix": `"academic"`,
			"pagination": `"none"`,
			"items_key":  `"requests"`,
		},
		apiBasePath: next.JoinRequestsPendingAPIBasePath,
	}
	bundleExpectations[next.ScreenJoinRequestFormKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "title", "page_title", "edit_title", "write_mode", "always_send",
			"api_prefix", "api_base_path", "item_path", "fields", "texts", "actions",
		},
		slotValues: map[string]string{
			"api_prefix":  `"academic"`,
			"write_mode":  `"direct"`,
			"always_send": `[]`,
			"item_path":   `"/{id}"`,
		},
		apiBasePath:   next.JoinRequestsAPIBasePath,
		actionsPrefix: next.PermApproveSchoolTeacher,
	}
}

// joinRequestItem es lo que el formulario lee de una solicitud.
type joinRequestItem struct {
	Status              string `json:"status"`
	InvitationType      string `json:"invitation_type"`
	InvitationTypeLabel string `json:"invitation_type_label"`
	ApplicantName       string `json:"applicant_name"`
	ApplicantEmail      string `json:"applicant_email"`
	AcademicUnitName    string `json:"academic_unit_name"`
	RequestedAt         string `json:"requested_at"`
}

func readJoinRequest(t *testing.T, bearer, id string) joinRequestItem {
	t.Helper()
	status, raw := call(t, academic(t), http.MethodGet, next.JoinRequestsAPIBasePath+"/"+id, bearer, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	var item joinRequestItem
	require.NoError(t, json.Unmarshal(raw, &item), "%s", raw)
	return item
}

func rejectJoinRequest(t *testing.T, bearer, id string) (int, []byte) {
	t.Helper()
	return call(t, academic(t), http.MethodPost, next.JoinRequestsAPIBasePath+"/"+id+"/reject", bearer, nil)
}

// activeRoles cuenta los roles activos de quien pide entrar en San Ignacio.
func activeRoles(t *testing.T, who applicant) int {
	t.Helper()
	return countRows(t, `SELECT count(*) FROM iam.user_roles ur JOIN iam.roles r ON r.id = ur.role_id
		WHERE ur.user_id = ? AND ur.is_active AND r.name = ? AND ur.school_id = ?`,
		who.userID, who.role, next.SchoolSanIgnacioID)
}

// TestJoinRequestWithoutUnit es el recorrido de la HU-05.3: el directivo, sin
// unidad en el token, ve la solicitud en la bandeja, la lee y la aprueba en una
// sola llamada.
func TestJoinRequestWithoutUnit(t *testing.T) {
	admin := schoolAdminSession(t)
	require.Empty(t, admin.ActiveContext.AcademicUnitID, "el directivo no trae unidad")
	want := map[string]joinRequestItem{
		next.RoleTeacher: {ApplicantName: "Tomás Ibarra", InvitationTypeLabel: "Profesor"},
		next.RoleStudent: {ApplicantName: "Lucas Peña", InvitationTypeLabel: "Estudiante"},
	}
	for _, who := range []applicant{teacherApplicant, studentApplicant} {
		t.Run(who.role, func(t *testing.T) {
			id := createJoinRequest(t, who)
			pending := listJoinRequests(t, admin.AccessToken, joinRequestsPending)
			require.Len(t, pending, 1)
			require.Equal(t, id, pending[0].ID)

			item := readJoinRequest(t, admin.AccessToken, id)
			require.NotEmpty(t, item.RequestedAt)
			expected := want[who.role]
			expected.Status, expected.InvitationType, expected.ApplicantEmail = "pending", who.role, who.email
			expected.AcademicUnitName, expected.RequestedAt = "5to A", item.RequestedAt
			require.Equal(t, expected, item)

			status, raw := approve(t, admin.AccessToken, id)
			require.Equalf(t, http.StatusOK, status, "%s", raw)
			require.Equal(t, "approved", readJoinRequest(t, admin.AccessToken, id).Status, "una sola llamada")
			require.Empty(t, listJoinRequests(t, admin.AccessToken, joinRequestsPending))
			require.Equal(t, 1, activeMemberships(t, who))
			require.Equal(t, 1, activeRoles(t, who))
		})
	}
}

// TestJoinRequestRejected: rechazar no deja membresía ni rol; resolverla otra vez
// es un 409 y no cambia nada.
func TestJoinRequestRejected(t *testing.T) {
	admin := schoolAdminSession(t).AccessToken
	id := createJoinRequest(t, studentApplicant)
	status, raw := rejectJoinRequest(t, admin, id)
	require.Equalf(t, http.StatusOK, status, "%s", raw)

	status, raw = rejectJoinRequest(t, admin, id)
	requireAdmissionRefused(t, status, raw, http.StatusConflict, "JOIN_REQUEST_NOT_PENDING")
	status, raw = approve(t, admin, id)
	requireAdmissionRefused(t, status, raw, http.StatusConflict, "JOIN_REQUEST_NOT_PENDING")

	require.Equal(t, "rejected", readJoinRequest(t, admin, id).Status)
	require.Empty(t, listJoinRequests(t, admin, joinRequestsPending))
	require.Zero(t, activeMemberships(t, studentApplicant))
	require.Zero(t, activeRoles(t, studentApplicant))
}

// TestJoinRequestsStayInTheirSchool: la directora de dos escuelas ve en cada
// bandeja solo lo de esa escuela (P7). Con la Academia elegida, leer, aprobar o
// rechazar la de San Ignacio da 404 y la deja pendiente.
func TestJoinRequestsStayInTheirSchool(t *testing.T) {
	id := createJoinRequest(t, teacherApplicant)
	director := exchange(t, next.TwoSchoolsAdminEmail).AccessToken
	in := func(school string) string {
		status, raw := roleflow.SwitchSubject(t, roleflow.Get().Server, director, "", school, "")
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		return parseSession(t, raw).AccessToken
	}
	here, other := in(next.SchoolSanIgnacioID), in(next.SchoolAcademyID)

	// El alumno pide entrar en la Academia.
	cleanupApplicant(t, studentApplicant)
	t.Cleanup(func() { cleanupApplicant(t, studentApplicant) })
	status, raw := call(t, academic(t), http.MethodPost, invitationsPath, other, map[string]any{
		"academic_unit_id": next.UnitClassMondayID, "invitation_type": next.RoleStudent, "label": admissionsLabel,
	})
	require.Equalf(t, http.StatusCreated, status, "%s", raw)
	var invitation invitationView
	require.NoError(t, json.Unmarshal(raw, &invitation), "%s", raw)
	student := exchangeWithoutSchool(t, studentApplicant.email).AccessToken
	status, raw = call(t, academic(t), http.MethodPost, redeemPath, student, map[string]any{"code": invitation.Code})
	require.Equalf(t, http.StatusCreated, status, "%s", raw)
	theirs := listJoinRequests(t, student, myJoinRequestsPath)
	require.Len(t, theirs, 1)

	for bearer, want := range map[string]string{here: id, other: theirs[0].ID} {
		pending := listJoinRequests(t, bearer, joinRequestsPending)
		require.Len(t, pending, 1)
		require.Equal(t, want, pending[0].ID)
	}

	status, raw = call(t, academic(t), http.MethodGet, next.JoinRequestsAPIBasePath+"/"+id, other, nil)
	requireAdmissionRefused(t, status, raw, http.StatusNotFound, "JOIN_REQUEST_NOT_FOUND")
	status, raw = approve(t, other, id)
	requireAdmissionRefused(t, status, raw, http.StatusNotFound, "JOIN_REQUEST_NOT_FOUND")
	status, raw = rejectJoinRequest(t, other, id)
	requireAdmissionRefused(t, status, raw, http.StatusNotFound, "JOIN_REQUEST_NOT_FOUND")
	require.Equal(t, "pending", readJoinRequest(t, here, id).Status)
}
