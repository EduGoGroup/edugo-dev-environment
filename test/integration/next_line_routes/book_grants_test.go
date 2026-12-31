//go:build integration

package next_line_routes_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/EduGoGroup/edugo-infrastructure/postgres/seeds/next"
)

// grantsAwaitingTheirRoute son los grants del docente sembrados antes que la ruta que abren
// (AR-06.10), cada uno con la ficha que la trae. Esa ficha quita los suyos, y la última borra la lista.
var grantsAwaitingTheirRoute = map[string]string{
	next.PermBooksCreate:        "AR-06.11",
	next.PermBooksRead:          "AR-06.11b",
	next.PermBooksDownload:      "AR-06.11b",
	next.PermBooksUpdate:        "AR-06.11b",
	next.PermBooksShare:         "AR-06.11b",
	next.PermBooksDelete:        "AR-06.11b",
	next.PermBookSectionsRead:   "AR-06.12",
	next.PermBookSectionsCreate: "AR-06.12",
	next.PermBookSectionsUpdate: "AR-06.12",
	next.PermBookSectionsDelete: "AR-06.12",
}

// awaitingGrants son las claves de grantsAwaitingTheirRoute, para la lista de grants del docente.
func awaitingGrants() []string { return slices.Collect(maps.Keys(grantsAwaitingTheirRoute)) }

// TestAwaitingGrantsHaveNoRouteYet vacía la lista: una clave que ya tiene ruta en la tabla sale de aquí.
func TestAwaitingGrantsHaveNoRouteYet(t *testing.T) {
	for _, r := range routeTable {
		story, waiting := grantsAwaitingTheirRoute[r.Permission]
		require.Falsef(t, waiting, "%s ya abre %s %s: quítala de grantsAwaitingTheirRoute (%s)", r.Permission, r.Method, r.Path, story)
	}
}
