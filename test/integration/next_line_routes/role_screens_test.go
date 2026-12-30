//go:build integration

package next_line_routes_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/EduGoGroup/edugo-shared/auth"
	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

const (
	syncBundlePath    = "/api/v1/sync/bundle"
	syncDeltaPath     = "/api/v1/sync/delta"
	resolveKeyPath    = "/api/v1/screen-config/resolve/key/"
	screenHashPrefix  = "screen:"
	inventedScreenKey = "gone-screen"
)

// roleSessions opens one session per role of the line.
func roleSessions(t *testing.T) map[string]session {
	t.Helper()
	return map[string]session{
		next.RoleTeacher:     teacherSession(t),
		next.RoleStudent:     exchange(t, next.StudentEmail),
		next.RoleGuardian:    guardianSession(t),
		next.RoleSchoolAdmin: schoolAdminSession(t),
	}
}

// roleScreens computes from the seed the screens of a role: the active ones
// whose required permission its grants cover. No number is written down.
func roleScreens(t *testing.T, role string) []string {
	t.Helper()
	contract := next.BuildContract()
	var grants auth.Grants
	for _, r := range contract.Roles {
		if r.Name != role {
			continue
		}
		for _, grant := range contract.Grants {
			switch {
			case grant.RoleID != r.ID:
			case grant.Effect == "deny":
				grants.Deny = append(grants.Deny, grant.Pattern)
			default:
				grants.Allow = append(grants.Allow, grant.Pattern)
			}
		}
	}
	require.NotEmptyf(t, grants.Allow, "the seed gives %s no grant", role)

	var keys []string
	for _, screen := range contract.Screens {
		require.NotNilf(t, screen.RequiredPermission, "%s has no required permission", screen.ScreenKey)
		if screen.IsActive && auth.EvaluateGrants(grants, *screen.RequiredPermission) {
			keys = append(keys, screen.ScreenKey)
		}
	}
	require.NotEmptyf(t, keys, "the seed gives %s no screen", role)
	return keys
}

// menuNode is what the suite reads of a menu item of the bundle.
type menuNode struct {
	Key      string            `json:"key"`
	Screens  map[string]string `json:"screens"`
	Children []menuNode        `json:"children"`
}

// roleBundle is what the suite reads of the bundle of a role.
type roleBundle struct {
	Menu    []menuNode              `json:"menu"`
	Screens map[string]bundleScreen `json:"screens"`
	Hashes  map[string]string       `json:"hashes"`
}

func fetchBundle(t *testing.T, s session) roleBundle {
	t.Helper()
	status, raw := call(t, platform(t), http.MethodGet, syncBundlePath, s.AccessToken, nil)
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	var bundle roleBundle
	require.NoError(t, json.Unmarshal(raw, &bundle), "%s", raw)
	return bundle
}

// requireScreenNotFound asserts a denied `resolve/key` cell: a 404 with the
// body of a screen that does not exist, so nothing tells the two apart.
func requireScreenNotFound(t *testing.T, label string, s session, status int, raw []byte) {
	t.Helper()
	require.Equalf(t, http.StatusNotFound, status, "%s: %s", label, raw)
	inventedStatus, invented := call(t, platform(t), http.MethodGet, resolveKeyPath+inventedScreenKey, s.AccessToken, nil)
	require.Equalf(t, http.StatusNotFound, inventedStatus, "%s: %s", inventedScreenKey, invented)
	require.JSONEqf(t, string(invented), string(raw), "%s: not the body of an invented screen", label)
}

// TestForeignScreensAreNotFound asks, with the token of each role, for every
// screen of the line that is not its own.
func TestForeignScreensAreNotFound(t *testing.T) {
	for role, s := range roleSessions(t) {
		own := roleScreens(t, role)
		for _, screen := range next.BuildContract().Screens {
			if slices.Contains(own, screen.ScreenKey) {
				continue
			}
			t.Run(role+" "+screen.ScreenKey, func(t *testing.T) {
				status, raw := call(t, platform(t), http.MethodGet, resolveKeyPath+screen.ScreenKey, s.AccessToken, nil)
				requireScreenNotFound(t, role+" "+screen.ScreenKey, s, status, raw)
			})
		}
	}
}

// TestDeltaRemovesTheScreensTheRoleLacks sends the hashes of the school admin
// with the token of the teacher: `removed` names the admin's screens that the
// teacher does not have, and nothing else.
func TestDeltaRemovesTheScreensTheRoleLacks(t *testing.T) {
	hashes := fetchBundle(t, schoolAdminSession(t)).Hashes
	teacher := roleScreens(t, next.RoleTeacher)
	var want []string
	for _, key := range roleScreens(t, next.RoleSchoolAdmin) {
		require.Containsf(t, hashes, screenHashPrefix+key, "the admin holds no hash of %s", key)
		if !slices.Contains(teacher, key) {
			want = append(want, screenHashPrefix+key)
		}
	}
	require.NotEmpty(t, want, "the seed gives the teacher every screen of the admin")

	status, raw := call(t, platform(t), http.MethodPost, syncDeltaPath, teacherSession(t).AccessToken,
		map[string]any{"hashes": hashes})
	require.Equalf(t, http.StatusOK, status, "%s", raw)
	var delta struct {
		Removed []string `json:"removed"`
	}
	require.NoError(t, json.Unmarshal(raw, &delta), "%s", raw)
	require.ElementsMatch(t, want, delta.Removed)
}

// TestMenuScreensAreInTheBundle asserts that no menu leads to a screen that its
// bundle does not carry.
func TestMenuScreensAreInTheBundle(t *testing.T) {
	for role, s := range roleSessions(t) {
		t.Run(role, func(t *testing.T) {
			bundle := fetchBundle(t, s)
			named := 0
			var walk func(items []menuNode)
			walk = func(items []menuNode) {
				for _, item := range items {
					for kind, key := range item.Screens {
						named++
						require.Containsf(t, bundle.Screens, key, "%s: the %s of «%s» is not in the bundle", role, kind, item.Key)
					}
					walk(item.Children)
				}
			}
			walk(bundle.Menu)
			require.NotZerof(t, named, "the menu of %s names no screen", role)
		})
	}
}
