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

var (
	subjectSeq  atomic.Uint64
	offeringSeq atomic.Uint64
)

func init() {
	bundleExpectations[next.ScreenSubjectsListKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "title", "page_title", "api_prefix", "api_base_path",
			"pagination", "items_key", "total_key", "empty_state_title",
			"empty_state_description", "columns", "actions",
		},
		slotValues: map[string]string{
			"api_prefix": `"academic"`,
			"pagination": `{"page_param": "page", "size_param": "limit", "size": 20}`,
			"items_key":  `"subjects"`,
			"total_key":  `"total"`,
		},
		apiBasePath:   next.SubjectsAPIBasePath,
		actionsPrefix: "academic.subjects.",
	}
	bundleExpectations[next.ScreenSubjectFormKey] = screenExpectation{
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
		apiBasePath:   next.SubjectsAPIBasePath,
		actionsPrefix: "academic.subjects.",
	}
	bundleExpectations[next.ScreenSubjectOfferingsListKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "title", "page_title", "form", "parent_param",
			"api_prefix", "api_base_path", "pagination", "items_key", "total_key",
			"empty_state_title", "empty_state_description", "columns", "unit_filter", "actions",
		},
		slotValues: map[string]string{
			"api_prefix":   `"academic"`,
			"form":         `"` + next.ScreenSubjectOfferingFormKey + `"`,
			"parent_param": `"subject_id"`,
			"pagination":   `{"page_param": "page", "size_param": "limit", "size": 20}`,
			"items_key":    `"offerings"`,
			"total_key":    `"total"`,
		},
		apiBasePath:   next.SubjectOfferingsChildAPIPath,
		actionsPrefix: "academic.subject_offerings.",
	}
	bundleExpectations[next.ScreenSubjectOfferingFormKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "title", "page_title", "edit_title", "write_mode",
			"always_send", "api_prefix", "api_base_path", "item_path",
			"parent_body", "fields", "texts", "errors", "actions",
		},
		slotValues: map[string]string{
			"api_prefix":  `"academic"`,
			"write_mode":  `"direct"`,
			"always_send": `[]`,
			"item_path":   `"/{id}"`,
			"parent_body": `{"subject_id": "subject_id"}`,
		},
		apiBasePath:   next.SubjectOfferingsAPIBasePath,
		actionsPrefix: "academic.subject_offerings.",
	}
}

func nextZZSubjectName() string {
	return fmt.Sprintf("ZZ Materia %d", subjectSeq.Add(1))
}

func nextZZSectionLabel() string {
	return fmt.Sprintf("ZZ%d", offeringSeq.Add(1))
}

func createZZSubject(t *testing.T, adminBearer string) string {
	t.Helper()
	name := nextZZSubjectName()
	status, raw := call(t, academic(t), http.MethodPost, subjectsPath, adminBearer, map[string]any{
		"name": name,
		"code": "ZZ-MAT",
	})
	require.Equalf(t, http.StatusCreated, status, "crear materia %s: %s", name, raw)
	var out struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
	require.NotEmpty(t, out.ID, "materia sin id: %s", raw)
	t.Cleanup(func() { cleanupZZSubjectByID(t, out.ID) })
	return out.ID
}

func createZZOffering(t *testing.T, adminBearer, subjectID string) string {
	t.Helper()
	section := nextZZSectionLabel()
	status, raw := call(t, academic(t), http.MethodPost, subjectOfferingsPath, adminBearer, map[string]any{
		"subject_id":            subjectID,
		"academic_unit_id":      next.UnitFifthAID,
		"period_id":             next.PeriodSanIgnacioID,
		"teacher_membership_id": next.MembershipTeacherFifthAID,
		"section_label":         section,
	})
	require.Equalf(t, http.StatusCreated, status, "crear sesión %s: %s", section, raw)
	var out struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
	require.NotEmpty(t, out.ID, "sesión sin id: %s", raw)
	t.Cleanup(func() { cleanupZZOfferingByID(t, out.ID) })
	return out.ID
}

func cleanupZZOfferingByID(t *testing.T, id string) {
	t.Helper()
	if err := roleflow.Get().DB.Exec("DELETE FROM academic.subject_offerings WHERE id = ?", id).Error; err != nil {
		t.Errorf("borrar físicamente sesión de prueba %s: %v", id, err)
	}
}

func cleanupZZSubjectByID(t *testing.T, id string) {
	t.Helper()
	if err := roleflow.Get().DB.Exec("DELETE FROM academic.subject_offerings WHERE subject_id = ?", id).Error; err != nil {
		t.Errorf("borrar físicamente sesiones de materia %s: %v", id, err)
	}
	if err := roleflow.Get().DB.Exec("DELETE FROM academic.subjects WHERE id = ?", id).Error; err != nil {
		t.Errorf("borrar físicamente materia de prueba %s: %v", id, err)
	}
}

func cleanupZZSubjectsAndOfferings(t *testing.T) {
	t.Helper()
	db := roleflow.Get().DB
	if err := db.Exec(
		"DELETE FROM academic.subject_offerings WHERE school_id = ? AND (section_label LIKE 'ZZ%' OR subject_id IN (SELECT id FROM academic.subjects WHERE school_id = ? AND name LIKE 'ZZ %'))",
		next.SchoolSanIgnacioID, next.SchoolSanIgnacioID,
	).Error; err != nil {
		t.Errorf("borrar físicamente sesiones ZZ residuales: %v", err)
	}
	if err := db.Exec(
		"DELETE FROM academic.subjects WHERE school_id = ? AND name LIKE 'ZZ %'",
		next.SchoolSanIgnacioID,
	).Error; err != nil {
		t.Errorf("borrar físicamente materias ZZ residuales: %v", err)
	}
}

// subjectConcretePath resuelve :id y la consulta de docentes para las rutas de
// materias, sesiones y membresías en TestRouteTable.
func subjectConcretePath(t *testing.T, r route) string {
	t.Helper()
	switch r.Path {
	case subjectsPath:
		if r.Method == http.MethodPost {
			t.Cleanup(func() { cleanupZZSubjectsAndOfferings(t) })
		}
		return r.Path
	case subjectByIDPath:
		id := createZZSubject(t, schoolAdminSession(t).AccessToken)
		return strings.Replace(r.Path, ":id", id, 1)
	case subjectOfferingsPath:
		if r.Method == http.MethodPost {
			t.Cleanup(func() { cleanupZZSubjectsAndOfferings(t) })
		}
		return r.Path
	case subjectOfferingByIDPath:
		id := createZZOffering(t, schoolAdminSession(t).AccessToken, next.SubjectMathID)
		return strings.Replace(r.Path, ":id", id, 1)
	case membershipsByRolePath:
		return r.Path + "?role_key=teacher"
	default:
		return r.Path
	}
}

func subjectBody(r route) (any, bool) {
	switch {
	case r.API != apiAcademic:
		return nil, false
	case r.Method == http.MethodPost && r.Path == subjectsPath:
		return map[string]any{
			"name": nextZZSubjectName(),
			"code": "ZZ-NEW",
		}, true
	case r.Method == http.MethodPut && r.Path == subjectByIDPath:
		return map[string]any{
			"name": nextZZSubjectName() + " editada",
			"code": "ZZ-UPD",
		}, true
	case r.Method == http.MethodPost && r.Path == subjectOfferingsPath:
		return map[string]any{
			"subject_id":       next.SubjectMathID,
			"academic_unit_id": next.UnitFifthAID,
			"period_id":        next.PeriodSanIgnacioID,
			"section_label":    nextZZSectionLabel(),
		}, true
	case r.Method == http.MethodPut && r.Path == subjectOfferingByIDPath:
		return map[string]any{
			"section_label": nextZZSectionLabel(),
		}, true
	default:
		return nil, false
	}
}

type subjectView struct {
	ID             string  `json:"id"`
	SchoolID       string  `json:"school_id"`
	AcademicUnitID *string `json:"academic_unit_id"`
	Name           string  `json:"name"`
	Code           string  `json:"code"`
	Description    string  `json:"description"`
	CreatedAt      string  `json:"created_at"`
	UpdatedAt      string  `json:"updated_at"`
}

type offeringView struct {
	ID                  string  `json:"id"`
	SchoolID            string  `json:"school_id"`
	SubjectID           string  `json:"subject_id"`
	SubjectName         string  `json:"subject_name"`
	AcademicUnitID      string  `json:"academic_unit_id"`
	PeriodID            string  `json:"period_id"`
	PeriodName          string  `json:"period_name"`
	TeacherMembershipID *string `json:"teacher_membership_id"`
	TeacherName         string  `json:"teacher_name"`
	SectionLabel        string  `json:"section_label"`
	CreatedAt           string  `json:"created_at"`
	UpdatedAt           string  `json:"updated_at"`
}

func getSubject(t *testing.T, bearer, id string) subjectView {
	t.Helper()
	status, raw := call(t, academic(t), http.MethodGet, subjectsPath+"/"+id, bearer, nil)
	require.Equalf(t, http.StatusOK, status, "GET materia %s: %s", id, raw)
	var out subjectView
	require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
	return out
}

func getOffering(t *testing.T, bearer, id string) offeringView {
	t.Helper()
	status, raw := call(t, academic(t), http.MethodGet, subjectOfferingsPath+"/"+id, bearer, nil)
	require.Equalf(t, http.StatusOK, status, "GET sesión %s: %s", id, raw)
	var out offeringView
	require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
	return out
}

// TestSubjectsAndOfferingsLifecycle comprueba CA-04.E.escritura, CA-04.1.escuela,
// las fechas en UTC (bug 0219) y el PUT con `teacher_membership_id: null`
// (leído y no ejecutado en fase 1):
//   - crear y editar una materia dejan su fila exacta y repetir el nombre da 409;
//   - crear una sesión en 5to A con el período de la raíz y la docente deja su
//     fila y el filtro por unidad acota sin unidad en el token;
//   - cambiar el docente lo cambia, `teacher_membership_id: null` lo limpia en
//     la BD y en la respuesta, y volver a asignarlo lo restaura.
func TestSubjectsAndOfferingsLifecycle(t *testing.T) {
	admin := schoolAdminSession(t)
	t.Cleanup(func() { cleanupZZSubjectsAndOfferings(t) })

	// Lista de materias: trae la sembrada Matematicas con fechas en Z.
	status, raw := call(t, academic(t), http.MethodGet, subjectsPath+"?page=1&limit=20", admin.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "GET materias: %s", raw)
	var subjList struct {
		Subjects []subjectView `json:"subjects"`
		Total    int           `json:"total"`
	}
	require.NoError(t, json.Unmarshal(raw, &subjList), "%s", raw)
	require.GreaterOrEqual(t, subjList.Total, 1)
	var mathFound bool
	for _, s := range subjList.Subjects {
		if s.ID == next.SubjectMathID {
			mathFound = true
			require.Equal(t, "Matematicas", s.Name)
			require.Truef(t, strings.HasSuffix(s.CreatedAt, "Z"), "created_at sin Z: %q", s.CreatedAt)
			require.Truef(t, strings.HasSuffix(s.UpdatedAt, "Z"), "updated_at sin Z: %q", s.UpdatedAt)
		}
	}
	require.True(t, mathFound, "falta la materia sembrada Matematicas en %s", raw)

	// Crear materia sin unidad (catálogo de escuela) y verificar fila exacta.
	const createdName = "ZZ Historia"
	status, raw = call(t, academic(t), http.MethodPost, subjectsPath, admin.AccessToken, map[string]any{
		"name":        createdName,
		"code":        "HIS-01",
		"description": "Historia universal",
	})
	require.Equalf(t, http.StatusCreated, status, "POST materia: %s", raw)
	var createdSubject subjectView
	require.NoError(t, json.Unmarshal(raw, &createdSubject), "%s", raw)
	require.NotEmpty(t, createdSubject.ID)
	require.Equal(t, createdName, createdSubject.Name)
	require.Equal(t, "HIS-01", createdSubject.Code)
	require.Equal(t, "Historia universal", createdSubject.Description)
	require.Nil(t, createdSubject.AcademicUnitID)
	require.Truef(t, strings.HasSuffix(createdSubject.CreatedAt, "Z"), "created_at sin Z: %q", createdSubject.CreatedAt)

	// Repetir nombre responde 409 SUBJECT_NAME_ALREADY_EXISTS.
	status, raw = call(t, academic(t), http.MethodPost, subjectsPath, admin.AccessToken, map[string]any{
		"name": createdName,
	})
	require.Equalf(t, http.StatusConflict, status, "POST materia repetida: %s", raw)
	var errResp struct {
		Code string `json:"code"`
	}
	require.NoError(t, json.Unmarshal(raw, &errResp), "%s", raw)
	require.Equal(t, "SUBJECT_NAME_ALREADY_EXISTS", errResp.Code)

	// Editar materia actualiza nombre y código.
	const editedName = "ZZ Historia Moderna"
	status, raw = call(t, academic(t), http.MethodPut, subjectsPath+"/"+createdSubject.ID, admin.AccessToken, map[string]any{
		"name": editedName,
		"code": "HIS-02",
	})
	require.Equalf(t, http.StatusOK, status, "PUT materia: %s", raw)
	reloadedSubj := getSubject(t, admin.AccessToken, createdSubject.ID)
	require.Equal(t, editedName, reloadedSubj.Name)
	require.Equal(t, "HIS-02", reloadedSubj.Code)
	require.Nil(t, reloadedSubj.AcademicUnitID)

	// Períodos de 5to A con include_ancestors=true ofrece el de la raíz.
	status, raw = call(t, academic(t), http.MethodGet,
		periodsPath+"?academic_unit_id="+next.UnitFifthAID+"&include_ancestors=true", admin.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "GET períodos con ancestros: %s", raw)
	require.Contains(t, string(raw), next.PeriodSanIgnacioID)

	// Docentes de la escuela trae a Maria Martinez con full_name.
	status, raw = call(t, academic(t), http.MethodGet, membershipsByRolePath+"?role_key=teacher&limit=100", admin.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "GET docentes: %s", raw)
	var teachers struct {
		Memberships []struct {
			ID       string `json:"id"`
			FullName string `json:"full_name"`
		} `json:"memberships"`
		Total int `json:"total"`
	}
	require.NoError(t, json.Unmarshal(raw, &teachers), "%s", raw)
	var mariaFound bool
	for _, m := range teachers.Memberships {
		if m.ID == next.MembershipTeacherFifthAID {
			mariaFound = true
			require.Equal(t, "Maria Martinez", m.FullName)
		}
	}
	require.True(t, mariaFound, "falta Maria Martinez en %s", raw)

	// Crear sesión en 5to A con el período de la raíz y la docente Maria Martinez.
	status, raw = call(t, academic(t), http.MethodPost, subjectOfferingsPath, admin.AccessToken, map[string]any{
		"subject_id":            createdSubject.ID,
		"academic_unit_id":      next.UnitFifthAID,
		"period_id":             next.PeriodSanIgnacioID,
		"teacher_membership_id": next.MembershipTeacherFifthAID,
		"section_label":         "A",
	})
	require.Equalf(t, http.StatusCreated, status, "POST sesión: %s", raw)
	var createdOffering offeringView
	require.NoError(t, json.Unmarshal(raw, &createdOffering), "%s", raw)
	require.NotEmpty(t, createdOffering.ID)
	require.Equal(t, createdSubject.ID, createdOffering.SubjectID)
	require.Equal(t, next.UnitFifthAID, createdOffering.AcademicUnitID)
	require.Equal(t, next.PeriodSanIgnacioID, createdOffering.PeriodID)
	require.NotNil(t, createdOffering.TeacherMembershipID)
	require.Equal(t, next.MembershipTeacherFifthAID, *createdOffering.TeacherMembershipID)
	require.Equal(t, "A", createdOffering.SectionLabel)
	require.Truef(t, strings.HasSuffix(createdOffering.CreatedAt, "Z"), "created_at sin Z: %q", createdOffering.CreatedAt)
	require.Truef(t, strings.HasSuffix(createdOffering.UpdatedAt, "Z"), "updated_at sin Z: %q", createdOffering.UpdatedAt)

	// Repetir sesión responde 409 SUBJECT_OFFERING_ALREADY_EXISTS.
	status, raw = call(t, academic(t), http.MethodPost, subjectOfferingsPath, admin.AccessToken, map[string]any{
		"subject_id":            createdSubject.ID,
		"academic_unit_id":      next.UnitFifthAID,
		"period_id":             next.PeriodSanIgnacioID,
		"teacher_membership_id": next.MembershipTeacherFifthAID,
		"section_label":         "A",
	})
	require.Equalf(t, http.StatusConflict, status, "POST sesión repetida: %s", raw)
	errResp.Code = ""
	require.NoError(t, json.Unmarshal(raw, &errResp), "%s", raw)
	require.Equal(t, "SUBJECT_OFFERING_ALREADY_EXISTS", errResp.Code)

	// Lista hija con filtro de unidad: 5to A trae la sesión; raíz trae 0; sin filtro vuelve a traerla.
	listOfferings := func(query string) []offeringView {
		t.Helper()
		st, body := call(t, academic(t), http.MethodGet, subjectOfferingsPath+"?"+query, admin.AccessToken, nil)
		require.Equalf(t, http.StatusOK, st, "GET sesiones (%s): %s", query, body)
		var out struct {
			Offerings []offeringView `json:"offerings"`
			Total     int            `json:"total"`
		}
		require.NoError(t, json.Unmarshal(body, &out), "%s", body)
		require.Equal(t, len(out.Offerings), out.Total)
		return out.Offerings
	}
	inFifthA := listOfferings("subject_id=" + createdSubject.ID + "&academic_unit_id=" + next.UnitFifthAID)
	require.Len(t, inFifthA, 1)
	require.Equal(t, createdOffering.ID, inFifthA[0].ID)
	require.Equal(t, "Maria Martinez", inFifthA[0].TeacherName)
	require.Equal(t, "Primer Semestre 2026", inFifthA[0].PeriodName)
	require.Empty(t, listOfferings("subject_id="+createdSubject.ID+"&academic_unit_id="+next.UnitSanIgnacioRootID))
	require.Len(t, listOfferings("subject_id="+createdSubject.ID), 1)

	// Cambiar el docente por prof.gonzalez lo cambia en el servidor.
	status, raw = call(t, academic(t), http.MethodPut, subjectOfferingsPath+"/"+createdOffering.ID, admin.AccessToken, map[string]any{
		"teacher_membership_id": next.MembershipNonOwnerTeacherFifthAID,
	})
	require.Equalf(t, http.StatusOK, status, "PUT cambiar docente: %s", raw)
	reloadedOff := getOffering(t, admin.AccessToken, createdOffering.ID)
	require.NotNil(t, reloadedOff.TeacherMembershipID)
	require.Equal(t, next.MembershipNonOwnerTeacherFifthAID, *reloadedOff.TeacherMembershipID)

	// PUT con teacher_membership_id: null limpia el docente (HTTP y BD).
	status, raw = call(t, academic(t), http.MethodPut, subjectOfferingsPath+"/"+createdOffering.ID, admin.AccessToken, map[string]any{
		"teacher_membership_id": nil,
	})
	require.Equalf(t, http.StatusOK, status, "PUT docente null: %s", raw)
	reloadedOff = getOffering(t, admin.AccessToken, createdOffering.ID)
	require.Nil(t, reloadedOff.TeacherMembershipID, "el docente debe quedar nil tras PUT null")

	var dbTeacher *string
	require.NoError(t, roleflow.Get().DB.Raw(
		"SELECT teacher_membership_id::text FROM academic.subject_offerings WHERE id = ?",
		createdOffering.ID,
	).Scan(&dbTeacher).Error)
	require.Nil(t, dbTeacher, "teacher_membership_id en BD debe ser NULL tras PUT null")

	// Volver a asignar a Maria Martinez y cambiar solo la sección sin mandar docente lo conserva.
	status, raw = call(t, academic(t), http.MethodPut, subjectOfferingsPath+"/"+createdOffering.ID, admin.AccessToken, map[string]any{
		"teacher_membership_id": next.MembershipTeacherFifthAID,
	})
	require.Equalf(t, http.StatusOK, status, "PUT restaurar docente: %s", raw)
	status, raw = call(t, academic(t), http.MethodPut, subjectOfferingsPath+"/"+createdOffering.ID, admin.AccessToken, map[string]any{
		"section_label": "B",
	})
	require.Equalf(t, http.StatusOK, status, "PUT solo sección: %s", raw)
	reloadedOff = getOffering(t, admin.AccessToken, createdOffering.ID)
	require.NotNil(t, reloadedOff.TeacherMembershipID)
	require.Equal(t, next.MembershipTeacherFifthAID, *reloadedOff.TeacherMembershipID)
	require.Equal(t, "B", reloadedOff.SectionLabel)
}
