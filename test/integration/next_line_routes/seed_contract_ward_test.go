//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

// topicSectionsBlock es el bloque `files` de los dos detalles de un tema, el del
// alumno y el del representante: conserva el nombre, pero lista secciones (AR-06.15).
const topicSectionsBlock = `{
	"label": "Secciones", "items_key": "sections", "id_key": "id", "name_key": "name",
	"size_key": "file_size_bytes", "type_key": "media_type",
	"page_from_key": "page_from", "page_to_key": "page_to", "author_key": "author_name",
	"download_path": "/{id}/sections/{file_id}/download-url"
}`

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
			"api_prefix": `"learning"`,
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
	bundleExpectations[next.ScreenGuardianDashboardKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "title", "page_title", "api_prefix", "stats_path",
			"metrics", "shortcuts_label", "error_title", "retry_label", "actions",
		},
		slotValues: map[string]string{
			"api_prefix":      `"academic"`,
			"stats_path":      `"` + next.GuardianStatsAPIPath + `"`,
			"title":           `"Inicio"`,
			"shortcuts_label": `"Ver"`,
			"error_title":     `"No se pudo cargar el resumen"`,
			"retry_label":     `"Reintentar"`,
		},
		rendering: next.RenderingCombined,
	}
	bundleExpectations[next.ScreenWardMaterialDetailKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "api_prefix", "api_base_path", "item_path", "title_key", "sections", "files", "actions",
		},
		slotValues: map[string]string{
			"api_prefix": `"learning"`,
			"item_path":  `"/{id}"`,
			"title_key":  `"title"`,
			"files":      topicSectionsBlock,
		},
		apiBasePath:   next.WardMaterialsAPIBasePath,
		actionsPrefix: next.PermMyWardsMaterialsDownload,
	}
	bundleExpectations[next.ScreenWardAssessmentResultKey] = screenExpectation{
		slotKeys: []string{
			"rendering", "api_prefix", "api_base_path", "item_path", "sections", "result",
		},
		slotValues: map[string]string{
			"api_prefix": `"learning"`,
			"item_path":  `"/{id}/result"`,
		},
		apiBasePath: next.WardAssessmentsAPIBasePath,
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
			SlotData json.RawMessage `json:"slot_data"`
		} `json:"screens"`
	}
	require.NoError(t, json.Unmarshal(raw, &bundle), "%s", raw)

	decodeSlot := func(key string) struct {
		Columns []struct {
			Key    string            `json:"key"`
			Label  string            `json:"label"`
			Labels map[string]string `json:"labels"`
		} `json:"columns"`
		Sections []struct {
			Key   string `json:"key"`
			Label string `json:"label"`
		} `json:"sections"`
	} {
		rawSlot, exists := bundle.Screens[key]
		require.True(t, exists, "falta %s en el bundle", key)
		var out struct {
			Columns []struct {
				Key    string            `json:"key"`
				Label  string            `json:"label"`
				Labels map[string]string `json:"labels"`
			} `json:"columns"`
			Sections []struct {
				Key   string `json:"key"`
				Label string `json:"label"`
			} `json:"sections"`
		}
		require.NoError(t, json.Unmarshal(rawSlot.SlotData, &out), "%s: %s", key, rawSlot.SlotData)
		return out
	}

	grades := decodeSlot(next.ScreenWardGradesListKey)
	require.Len(t, grades.Columns, 5)
	wantGradesCols := [][2]string{
		{"subject_name", "Materia"},
		{"grade_value", "Nota"},
		{"grade_letter", "Letra"},
		{"notes", "Comentario"},
		{"finalized_at", "Cerrada"},
	}
	for i, want := range wantGradesCols {
		require.Equal(t, want[0], grades.Columns[i].Key)
		require.Equal(t, want[1], grades.Columns[i].Label)
	}

	att := decodeSlot(next.ScreenWardAttendanceListKey)
	require.Len(t, att.Columns, 3)
	require.Equal(t, "date", att.Columns[0].Key)
	require.Equal(t, "Fecha", att.Columns[0].Label)
	require.Equal(t, "status", att.Columns[1].Key)
	require.Equal(t, "Estado", att.Columns[1].Label)
	require.Equal(t, map[string]string{
		"present": "Presente",
		"absent":  "Ausente",
		"late":    "Tarde",
		"excused": "Justificada",
		"remote":  "Remota",
	}, att.Columns[1].Labels)
	require.Equal(t, "notes", att.Columns[2].Key)
	require.Equal(t, "Observación", att.Columns[2].Label)

	assess := decodeSlot(next.ScreenWardAssessmentsListKey)
	require.Len(t, assess.Columns, 3)
	for i, want := range [][2]string{{"assessment.title", "Evaluación"}, {"assessment.subject_name", "Materia"}, {"due_date", "Vence"}} {
		require.Equal(t, want[0], assess.Columns[i].Key)
		require.Equal(t, want[1], assess.Columns[i].Label)
	}

	mats := decodeSlot(next.ScreenWardMaterialsListKey)
	require.Len(t, mats.Columns, 3)
	for i, want := range [][2]string{{"title", "Título"}, {"subject_name", "Materia"}, {"created_at", "Publicado"}} {
		require.Equal(t, want[0], mats.Columns[i].Key)
		require.Equal(t, want[1], mats.Columns[i].Label)
	}

	annDetail := decodeSlot(next.ScreenAnnouncementDetailKey)
	require.Len(t, annDetail.Sections, 3)
	for i, want := range [][2]string{{"body", "Mensaje"}, {"published_at", "Publicado"}, {"expires_at", "Vigente hasta"}} {
		require.Equal(t, want[0], annDetail.Sections[i].Key)
		require.Equal(t, want[1], annDetail.Sections[i].Label)
	}

	dashEntry, ok := bundle.Screens[next.ScreenGuardianDashboardKey]
	require.True(t, ok, "falta %s en el bundle", next.ScreenGuardianDashboardKey)
	t.Logf("dashboard-guardian slot_data vivo: %s", dashEntry.SlotData)
	var dash struct {
		Metrics []struct {
			Key        string `json:"key"`
			Label      string `json:"label"`
			Format     string `json:"format"`
			CountKey   string `json:"count_key"`
			EmptyLabel string `json:"empty_label"`
		} `json:"metrics"`
		Actions []struct {
			ID         string `json:"id"`
			Scope      string `json:"scope"`
			Label      string `json:"label"`
			Opens      string `json:"opens"`
			Permission string `json:"permission"`
		} `json:"actions"`
	}
	require.NoError(t, json.Unmarshal(dashEntry.SlotData, &dash))
	require.Len(t, dash.Metrics, 3)
	require.Equal(t, "avg_grade", dash.Metrics[0].Key)
	require.Equal(t, "attendance_rate", dash.Metrics[1].Key)
	require.Equal(t, "total_subjects", dash.Metrics[2].Key)
	require.Len(t, dash.Actions, 5)
	wantShortcuts := [][4]string{
		{"open-grades", "Notas", next.ScreenWardGradesListKey, next.PermMyWardsGradesReadOwn},
		{"open-attendance", "Asistencia", next.ScreenWardAttendanceListKey, next.PermMyWardsAttendanceReadOwn},
		{"open-assessments", "Evaluaciones", next.ScreenWardAssessmentsListKey, next.PermMyWardsAssessmentsReadOwn},
		{"open-materials", "Materiales", next.ScreenWardMaterialsListKey, next.PermMyWardsMaterialsReadOwn},
		{"open-announcements", "Anuncios", next.ScreenAnnouncementsListKey, next.PermAnnouncementsRead},
	}
	for i, w := range wantShortcuts {
		require.Equal(t, w[0], dash.Actions[i].ID)
		require.Equal(t, "shortcut", dash.Actions[i].Scope)
		require.Equal(t, w[1], dash.Actions[i].Label)
		require.Equal(t, w[2], dash.Actions[i].Opens)
		require.Equal(t, w[3], dash.Actions[i].Permission)
	}
}
