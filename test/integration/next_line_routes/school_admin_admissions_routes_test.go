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
	invitationsPath        = "/api/v1/schools/invitations"
	invitationByIDPath     = invitationsPath + "/:id"
	invitationRevokePath   = invitationByIDPath + "/revoke"
	invitationTypesPath    = "/api/v1/schools/invitation-types"
	joinRequestsPending    = "/api/v1/schools/join-requests/pending"
	joinRequestByIDPath    = "/api/v1/schools/join-requests/:id"
	joinRequestApprovePath = joinRequestByIDPath + "/approve"
	joinRequestRejectPath  = joinRequestByIDPath + "/reject"
	redeemPath             = "/api/v1/invitations/redeem"
	myJoinRequestsPath     = "/api/v1/join-requests/mine"

	// admissionsLabel marca las invitaciones de la suite, para borrarlas.
	admissionsLabel = "ZZ next_line_routes"
)

// admissionRoutes son las rutas de las admisiones (AR-05.1): solo el directivo
// invita, ve las solicitudes y las resuelve. Aprobar pide dos sellos y no lleva
// permiso en la ruta: cada fila lleva el de escuela de su tipo, y los de unidad
// van en routeScopePermissions. Sin unidad en el token, el directivo recibe 200.
var admissionRoutes = []route{
	{apiAcademic, http.MethodPost, invitationsPath, next.PermInvitationsCreate, http.StatusCreated, schoolAdminOnly},
	{apiAcademic, http.MethodGet, invitationsPath, next.PermInvitationsRead, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodGet, invitationByIDPath, next.PermInvitationsRead, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodGet, invitationTypesPath, next.PermInvitationsRead, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodPost, invitationRevokePath, next.PermInvitationsRevoke, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodGet, joinRequestsPending, next.PermJoinRequestsRead, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodGet, joinRequestByIDPath, next.PermJoinRequestsRead, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodPost, joinRequestRejectPath, next.PermJoinRequestsReject, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodPost, joinRequestApprovePath, next.PermApproveSchoolTeacher, http.StatusOK, schoolAdminOnly},
	{apiAcademic, http.MethodPost, joinRequestApprovePath, next.PermApproveSchoolStudent, http.StatusOK, schoolAdminOnly},
}

// applicant es una cuenta sin escuela y el tipo de invitación con que entra, que
// en la línea se llama igual que su rol.
type applicant struct{ email, userID, role string }

var (
	teacherApplicant = applicant{next.ApplicantTeacherEmail, next.ApplicantTeacherUserID, next.RoleTeacher}
	studentApplicant = applicant{next.ApplicantStudentEmail, next.ApplicantStudentUserID, next.RoleStudent}
)

// admissionConcretePath pone en `:id` una invitación o una solicitud propia de la
// celda: aprobar y rechazar consumen la suya.
func admissionConcretePath(t *testing.T, r route) (string, bool) {
	t.Helper()
	switch r.Path {
	case invitationsPath, invitationTypesPath, joinRequestsPending:
		t.Cleanup(func() { cleanupInvitations(t) })
		return r.Path, true
	case invitationByIDPath, invitationRevokePath:
		return strings.Replace(r.Path, ":id", createInvitation(t, next.RoleTeacher).ID, 1), true
	case joinRequestByIDPath, joinRequestApprovePath, joinRequestRejectPath:
		who := teacherApplicant
		if r.Permission == next.PermApproveSchoolStudent {
			who = studentApplicant
		}
		return strings.Replace(r.Path, ":id", createJoinRequest(t, who), 1), true
	default:
		return "", false
	}
}

func admissionBody(r route) (any, bool) {
	switch r.Path {
	case invitationsPath:
		return invitationRequest(next.RoleTeacher), r.Method == http.MethodPost
	case invitationRevokePath, joinRequestApprovePath, joinRequestRejectPath:
		return nil, true
	default:
		return nil, false
	}
}

func invitationRequest(invitationType string) map[string]any {
	return map[string]any{
		"academic_unit_id": next.UnitFifthAID, "invitation_type": invitationType, "label": admissionsLabel,
	}
}

// requireDeniedCell afirma una celda denegada de la tabla: sin unidad donde la
// ruta la exige (428), al aprobar (403 APPROVAL_FORBIDDEN, que lo decide el caso
// de uso), al pedir por clave una pantalla ajena (404, como si no existiera) y en
// el resto (403 INSUFFICIENT_PERMISSIONS).
func requireDeniedCell(t *testing.T, r route, role string, s session, status int, raw []byte) {
	t.Helper()
	label := role + " " + r.Method + " " + r.Path
	switch {
	case s.ActiveContext.AcademicUnitID == "" && requiresUnit(r):
		requireNoActiveUnit(t, label, status, raw)
	case strings.HasPrefix(r.Path, resolveKeyPath):
		requireScreenNotFound(t, label, s, status, raw)
	case r.Path == joinRequestApprovePath:
		requireAdmissionRefused(t, status, raw, http.StatusForbidden, "APPROVAL_FORBIDDEN")
	default:
		requireDenied(t, label, status, raw)
	}
}

func requireAdmissionRefused(t *testing.T, status int, raw []byte, want int, code string) {
	t.Helper()
	require.Equalf(t, want, status, "%s", raw)
	var out struct {
		Code string `json:"code"`
	}
	require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
	require.Equalf(t, code, out.Code, "%s", raw)
}

type invitationView struct {
	ID   string `json:"id"`
	Code string `json:"code"`
}

// createInvitation invita a 5to A con la sesión del directivo y borra la
// invitación al terminar.
func createInvitation(t *testing.T, invitationType string) invitationView {
	t.Helper()
	t.Cleanup(func() { cleanupInvitations(t) })
	status, raw := call(t, academic(t), http.MethodPost, invitationsPath,
		schoolAdminSession(t).AccessToken, invitationRequest(invitationType))
	require.Equalf(t, http.StatusCreated, status, "invitar: %s", raw)
	var out invitationView
	require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
	require.NotEmpty(t, out.ID, "%s", raw)
	require.NotEmpty(t, out.Code, "%s", raw)
	return out
}

type joinRequestView struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	User   *struct {
		Email string `json:"email"`
	} `json:"user"`
}

func listJoinRequests(t *testing.T, bearer, path string) []joinRequestView {
	t.Helper()
	status, raw := call(t, academic(t), http.MethodGet, path, bearer, nil)
	require.Equalf(t, http.StatusOK, status, "GET %s: %s", path, raw)
	var out struct {
		Requests []joinRequestView `json:"requests"`
	}
	require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
	return out.Requests
}

// createJoinRequest canjea una invitación nueva con la cuenta sin escuela y
// devuelve el id de su solicitud, leído de `/join-requests/mine`.
// Limpia antes y después lo del solicitante: dos pendientes en la misma unidad
// son un 409, y una aprobada puede dejar membresía y rol.
func createJoinRequest(t *testing.T, who applicant) string {
	t.Helper()
	cleanupApplicant(t, who)
	t.Cleanup(func() { cleanupApplicant(t, who) })
	bearer := exchangeWithoutSchool(t, who.email).AccessToken
	status, raw := call(t, academic(t), http.MethodPost, redeemPath, bearer,
		map[string]any{"code": createInvitation(t, who.role).Code})
	require.Equalf(t, http.StatusCreated, status, "canjear el código: %s", raw)
	mine := listJoinRequests(t, bearer, myJoinRequestsPath)
	require.Len(t, mine, 1)
	require.Equal(t, "pending", mine[0].Status)
	return mine[0].ID
}

func cleanupInvitations(t *testing.T) {
	t.Helper()
	require.NoError(t, roleflow.Get().DB.Exec(
		"DELETE FROM academic.school_invitations WHERE label = ?", admissionsLabel).Error)
}

func cleanupApplicant(t *testing.T, who applicant) {
	t.Helper()
	for _, table := range []string{"academic.school_join_requests", "academic.memberships", "iam.user_roles"} {
		require.NoErrorf(t, roleflow.Get().DB.Exec("DELETE FROM "+table+" WHERE user_id = ?", who.userID).Error,
			"limpiar %s de %s", table, who.email)
	}
}

// exchangeWithoutSchool canjea una cuenta sin escuela: 200, sin escuelas y sin
// contexto.
func exchangeWithoutSchool(t *testing.T, email string) session {
	t.Helper()
	s := exchange(t, email)
	require.Empty(t, s.Schools)
	require.Empty(t, s.Wards)
	require.Nil(t, s.ActiveContext)
	return s
}

// schoolAdminInFifthA es el directivo con 5to A en el token: firma los dos sellos.
func schoolAdminInFifthA(t *testing.T) session {
	t.Helper()
	status, raw := roleflow.SwitchSubject(t, roleflow.Get().Server, schoolAdminSession(t).AccessToken, "",
		next.SchoolSanIgnacioID, next.UnitFifthAID)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	return parseSession(t, raw)
}

func approve(t *testing.T, bearer, requestID string) (int, []byte) {
	t.Helper()
	return call(t, academic(t), http.MethodPost, strings.Replace(joinRequestApprovePath, ":id", requestID, 1), bearer, nil)
}

func countRows(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, roleflow.Get().DB.Raw(query, args...).Scan(&n).Error)
	return n
}

func activeMemberships(t *testing.T, who applicant) int {
	t.Helper()
	return countRows(t, `SELECT count(*) FROM academic.memberships m
		JOIN academic.invitation_types it ON it.id = m.invitation_type_id
		WHERE m.user_id = ? AND m.school_id = ? AND m.academic_unit_id = ? AND it.key = ? AND m.status = 'active'`,
		who.userID, next.SchoolSanIgnacioID, next.UnitFifthAID, who.role)
}

// TestAdmissionJourney recorre invitar, canjear, aprobar y entrar con las cuentas
// sin escuela. El directivo elige 5to A y firma los dos sellos de una vez.
// El recorrido sin unidad, y que el rol es de la escuela, en
// TestJoinRequestWithoutUnit (HU-05.3).
func TestAdmissionJourney(t *testing.T) {
	for _, who := range []applicant{teacherApplicant, studentApplicant} {
		t.Run(who.role, func(t *testing.T) {
			requestID := createJoinRequest(t, who)

			admin := schoolAdminInFifthA(t).AccessToken
			pending := listJoinRequests(t, admin, joinRequestsPending)
			require.Len(t, pending, 1)
			require.Equal(t, requestID, pending[0].ID)
			require.NotNil(t, pending[0].User)
			require.Equal(t, who.email, pending[0].User.Email)
			require.Zero(t, activeMemberships(t, who), "pedir entrar no crea la membresía")

			status, raw := approve(t, admin, requestID)
			require.Equalf(t, http.StatusOK, status, "%s", raw)
			var approved joinRequestView
			require.NoError(t, json.Unmarshal(raw, &approved), "%s", raw)
			require.Equal(t, "approved", approved.Status)
			require.Empty(t, listJoinRequests(t, admin, joinRequestsPending))

			require.Equal(t, 1, activeMemberships(t, who))
			require.Equal(t, 1, countRows(t, `SELECT count(*) FROM iam.user_roles ur JOIN iam.roles r ON r.id = ur.role_id
				WHERE ur.user_id = ? AND ur.is_active AND r.name = ?`, who.userID, who.role))

			s := exchange(t, who.email)
			require.Len(t, s.Schools, 1)
			require.NotNil(t, s.ActiveContext, "con una escuela y un aula entra directo")
			require.Equal(t, who.role, s.ActiveContext.RoleName)
			require.Equal(t, next.SchoolSanIgnacioID, s.ActiveContext.SchoolID)
			require.Equal(t, next.UnitFifthAID, s.ActiveContext.AcademicUnitID)
		})
	}

	// Aprobar a la representante es de la HU-05.4: aquí solo canjea.
	t.Run(next.RoleGuardian, func(t *testing.T) { exchangeWithoutSchool(t, next.ApplicantGuardianEmail) })
}

// TestInvitationsStayInTheirSchool: la directora de dos escuelas, con la Academia
// elegida, no ve la invitación creada en San Ignacio; con San Ignacio, sí.
func TestInvitationsStayInTheirSchool(t *testing.T) {
	invitation := createInvitation(t, next.RoleTeacher)
	bearer := exchange(t, next.TwoSchoolsAdminEmail).AccessToken
	for school, visible := range map[string]bool{next.SchoolSanIgnacioID: true, next.SchoolAcademyID: false} {
		status, raw := roleflow.SwitchSubject(t, roleflow.Get().Server, bearer, "", school, "")
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		status, raw = call(t, academic(t), http.MethodGet, invitationsPath, parseSession(t, raw).AccessToken, nil)
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		require.Equalf(t, visible, strings.Contains(string(raw), invitation.ID), "escuela %s: %s", school, raw)
	}
}

// TestApproveBitesWithoutTheSeed son los casos rojos de aprobar: sin el sello de
// escuela del docente, 403; sin su equivalencia en San Ignacio, 422. Cada uno
// borra su fila y la repone, y ninguno crea la membresía.
func TestApproveBitesWithoutTheSeed(t *testing.T) {
	db := roleflow.Get().DB

	t.Run("without the school seal grant", func(t *testing.T) {
		var grant entities.RoleGrant
		require.NoError(t, db.Where("role_id = ? AND pattern = ?", next.RoleSchoolAdminID, next.PermApproveSchoolTeacher).
			First(&grant).Error)
		require.NoError(t, db.Delete(&grant).Error)
		t.Cleanup(func() { require.NoError(t, db.Create(&grant).Error) })

		status, raw := approve(t, schoolAdminInFifthA(t).AccessToken, createJoinRequest(t, teacherApplicant))
		requireAdmissionRefused(t, status, raw, http.StatusForbidden, "APPROVAL_FORBIDDEN")
		require.Zero(t, activeMemberships(t, teacherApplicant))
		t.Logf("rojo, como debe: status=%d body=%s", status, raw)
	})

	t.Run("without the teacher equivalence", func(t *testing.T) {
		var equivalence entities.SchoolInvitationRole
		require.NoError(t, db.Where("school_id = ? AND invitation_type_id = ?", next.SchoolSanIgnacioID, next.InvitationTypeTeacherID).
			First(&equivalence).Error)
		require.NoError(t, db.Delete(&equivalence).Error)
		t.Cleanup(func() { require.NoError(t, db.Create(&equivalence).Error) })

		status, raw := approve(t, schoolAdminInFifthA(t).AccessToken, createJoinRequest(t, teacherApplicant))
		requireAdmissionRefused(t, status, raw, http.StatusUnprocessableEntity, "INVITATION_TYPE_NOT_CONFIGURED")
		require.Zero(t, activeMemberships(t, teacherApplicant))
		t.Logf("rojo, como debe: status=%d body=%s", status, raw)
	})
}
