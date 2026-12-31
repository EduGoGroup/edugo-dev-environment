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

const (
	myTeachingPath = "/api/v1/me/teaching"
	mySubjectsPath = "/api/v1/me/subjects"
)

// teachingRoutes son las dos lecturas de lo que dicta el docente (AR-06.3). La
// persona y la unidad salen del token: no hay forma de pedir lo de otro.
var teachingRoutes = []route{
	{apiAcademic, http.MethodGet, myTeachingPath, next.PermMyTeachingReadOwn, http.StatusOK, teacherOnly},
	{apiAcademic, http.MethodGet, mySubjectsPath, next.PermMyTeachingReadOwn, http.StatusOK, teacherOnly},
}

// TestTeacherReadsOnlyWhatSheTeaches: la titular ve sus tres clases; el
// docente que no dicta nada, con el mismo permiso y en la misma aula, ninguna.
func TestTeacherReadsOnlyWhatSheTeaches(t *testing.T) {
	offerings := func(bearer string) []string {
		status, raw := call(t, academic(t), http.MethodGet, myTeachingPath, bearer, nil)
		require.Equalf(t, http.StatusOK, status, "%s", raw)
		var out struct {
			Offerings []struct {
				ID string `json:"offering_id"`
			} `json:"subject_offerings"`
		}
		require.NoError(t, json.Unmarshal(raw, &out), "%s", raw)
		ids := []string{}
		for _, o := range out.Offerings {
			ids = append(ids, o.ID)
		}
		return ids
	}
	require.ElementsMatch(t, []string{next.OfferingMathID, next.OfferingMathFifthBID, next.OfferingLanguageID}, offerings(teacherSession(t).AccessToken))
	require.Empty(t, offerings(exchange(t, next.NonOwnerTeacherEmail).AccessToken))
}

// TestSeededSchoolSettings: cada escuela tiene la IA encendida y su propia nota
// de corte en la base que leen las API.
func TestSeededSchoolSettings(t *testing.T) {
	for school, threshold := range map[string]string{
		next.SchoolSanIgnacioID: next.SanIgnacioPassThreshold,
		next.SchoolAcademyID:    next.AcademyPassThreshold,
	} {
		var rows []struct{ Key, Value string }
		require.NoError(t, roleflow.Get().DB.Raw(
			`SELECT key, value FROM academic.school_settings WHERE school_id = ?`, school).Scan(&rows).Error)
		got := map[string]string{}
		for _, r := range rows {
			got[r.Key] = r.Value
		}
		require.Equal(t, map[string]string{
			"llm.pipeline.mode":         "on",
			"llm.review.mode":           "local",
			"assessment.pass_threshold": threshold,
		}, got, school)
	}
}
