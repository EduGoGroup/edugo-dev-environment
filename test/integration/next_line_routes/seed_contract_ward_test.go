//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

func init() {
	bundleExpectations[next.ScreenWardGradesListKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "api_prefix", "api_base_path", "pagination",
			"items_key", "total_key", "columns", "empty_state_title", "empty_state_description",
		},
		slotValues: map[string]string{
			"api_prefix": `"academic"`,
			"pagination": `{"page_param": "page", "size_param": "limit", "size": 20}`,
			"items_key":  `"grades"`,
			"total_key":  `"total"`,
		},
		apiBasePath: next.WardGradesAPIBasePath,
	}
	bundleExpectations[next.ScreenWardAttendanceListKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "api_prefix", "api_base_path", "pagination",
			"items_key", "total_key", "columns", "empty_state_title", "empty_state_description",
		},
		slotValues: map[string]string{
			"api_prefix": `"academic"`,
			"pagination": `{"page_param": "page", "size_param": "limit", "size": 20}`,
			"items_key":  `"records"`,
			"total_key":  `"total"`,
		},
		apiBasePath: next.WardAttendanceAPIBasePath,
	}
	bundleExpectations[next.ScreenWardAssessmentsListKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "api_prefix", "api_base_path", "pagination",
			"items_key", "total_key", "row_id_key", "columns", "empty_state_title", "empty_state_description",
		},
		slotValues: map[string]string{
			"api_prefix": `"learning"`,
			"pagination": `"none"`,
			"items_key":  `"assessments"`,
			"total_key":  `"total"`,
			"row_id_key": `"assessment.id"`,
		},
		apiBasePath: next.WardAssessmentsAPIBasePath,
	}
	bundleExpectations[next.ScreenWardMaterialsListKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "api_prefix", "api_base_path", "pagination",
			"items_key", "total_key", "columns", "empty_state_title", "empty_state_description",
		},
		slotValues: map[string]string{
			"api_prefix": `"academic"`,
			"pagination": `{"page_param": "page", "size_param": "limit", "size": 20}`,
			"items_key":  `"materials"`,
			"total_key":  `"total"`,
		},
		apiBasePath: next.WardMaterialsAPIBasePath,
	}
	bundleExpectations[next.ScreenAnnouncementDetailKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "api_prefix", "api_base_path", "item_path", "title_key", "sections",
		},
		slotValues: map[string]string{
			"api_prefix": `"platform"`,
			"item_path":  `"/{id}"`,
			"title_key":  `"title"`,
		},
		apiBasePath: next.AnnouncementsAPIBasePath,
	}
}

// TestWardScreensBundleColumnsAndLabels fija las columnas exactas y las cinco
// etiquetas de estado en español de las dos listas del representante en el bundle.
func TestWardScreensBundleColumnsAndLabels(t *testing.T) {
	s := guardianSession(t)
	status, raw := call(t, platform(t), http.MethodGet, "/api/v1/sync/bundle", s.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)

	var bundle struct {
		Screens map[string]struct {
			SlotData struct {
				Columns []struct {
					Key    string            `json:"key"`
					Label  string            `json:"label"`
					Labels map[string]string `json:"labels"`
				} `json:"columns"`
				Sections []struct {
					Key   string `json:"key"`
					Label string `json:"label"`
				} `json:"sections"`
			} `json:"slot_data"`
		} `json:"screens"`
	}
	require.NoError(t, json.Unmarshal(raw, &bundle), "%s", raw)

	grades, ok := bundle.Screens[next.ScreenWardGradesListKey]
	require.True(t, ok, "falta %s en el bundle", next.ScreenWardGradesListKey)
	require.Len(t, grades.SlotData.Columns, 5)
	wantGradesCols := [][2]string{
		{"subject_name", "Materia"},
		{"grade_value", "Nota"},
		{"grade_letter", "Letra"},
		{"notes", "Comentario"},
		{"finalized_at", "Cerrada"},
	}
	for i, want := range wantGradesCols {
		require.Equal(t, want[0], grades.SlotData.Columns[i].Key)
		require.Equal(t, want[1], grades.SlotData.Columns[i].Label)
	}

	att, ok := bundle.Screens[next.ScreenWardAttendanceListKey]
	require.True(t, ok, "falta %s en el bundle", next.ScreenWardAttendanceListKey)
	require.Len(t, att.SlotData.Columns, 3)
	require.Equal(t, "date", att.SlotData.Columns[0].Key)
	require.Equal(t, "Fecha", att.SlotData.Columns[0].Label)
	require.Equal(t, "status", att.SlotData.Columns[1].Key)
	require.Equal(t, "Estado", att.SlotData.Columns[1].Label)
	require.Equal(t, map[string]string{
		"present": "Presente",
		"absent":  "Ausente",
		"late":    "Tarde",
		"excused": "Justificada",
		"remote":  "Remota",
	}, att.SlotData.Columns[1].Labels)
	require.Equal(t, "notes", att.SlotData.Columns[2].Key)
	require.Equal(t, "Observación", att.SlotData.Columns[2].Label)

	assess, ok := bundle.Screens[next.ScreenWardAssessmentsListKey]
	require.True(t, ok, "falta %s en el bundle", next.ScreenWardAssessmentsListKey)
	require.Len(t, assess.SlotData.Columns, 3)
	for i, want := range [][2]string{{"assessment.title", "Evaluación"}, {"assessment.subject_name", "Materia"}, {"due_date", "Vence"}} {
		require.Equal(t, want[0], assess.SlotData.Columns[i].Key)
		require.Equal(t, want[1], assess.SlotData.Columns[i].Label)
	}

	mats, ok := bundle.Screens[next.ScreenWardMaterialsListKey]
	require.True(t, ok, "falta %s en el bundle", next.ScreenWardMaterialsListKey)
	require.Len(t, mats.SlotData.Columns, 3)
	for i, want := range [][2]string{{"title", "Título"}, {"subject_name", "Materia"}, {"created_at", "Publicado"}} {
		require.Equal(t, want[0], mats.SlotData.Columns[i].Key)
		require.Equal(t, want[1], mats.SlotData.Columns[i].Label)
	}

	annDetail, ok := bundle.Screens[next.ScreenAnnouncementDetailKey]
	require.True(t, ok, "falta %s en el bundle", next.ScreenAnnouncementDetailKey)
	require.Len(t, annDetail.SlotData.Sections, 3)
	for i, want := range [][2]string{{"body", "Mensaje"}, {"published_at", "Publicado"}, {"expires_at", "Vigente hasta"}} {
		require.Equal(t, want[0], annDetail.SlotData.Sections[i].Key)
		require.Equal(t, want[1], annDetail.SlotData.Sections[i].Label)
	}
}
