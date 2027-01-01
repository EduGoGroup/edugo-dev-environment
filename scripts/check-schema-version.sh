#!/usr/bin/env bash
# Candado del esquema (AR-INFRA.3, R-254): las cuatro APIs y migrator/ piden exactamente la misma
# versión de edugo-infrastructure/postgres que test/. Cada API migra en sus pruebas con la suya, y
# compilar test/ no ve la diferencia: Go resuelve a la versión más alta de todas.
#
# Lee los go.mod en disco. Un repo que falta o una línea que no está también son rojo.
#
# Uso: check-schema-version.sh [raíz de edugo-dev-environment]
set -euo pipefail

MODULE="github.com/EduGoGroup/edugo-infrastructure/postgres"
ROOT="$(cd "${1:-$(dirname "$0")/..}" && pwd)"
SIBLINGS="$(dirname "$ROOT")"

# Versión que pide un go.mod; vacía si no la pide.
required_version() {
  awk -v module="$MODULE" '
    { sub(/\/\/.*/, "") }
    /=>/ { next }
    $1 == "require" && $2 == module { print $3 }
    $1 == module { print $2 }
  ' "$1"
}

failures=0

fail() {
  echo "✗ $1" >&2
  failures=$((failures + 1))
}

# Escribe el motivo del rojo, o nada si el go.mod se puede comparar.
unreadable_reason() {
  if [ ! -f "$1" ]; then
    echo "no existe ${1}"
  elif [ -z "$(required_version "$1")" ]; then
    echo "no pide ${MODULE} en ${1}"
  fi
}

reference="$ROOT/test/go.mod"
reason="$(unreadable_reason "$reference")"
if [ -n "$reason" ]; then
  fail "edugo-dev-environment/test: ${reason}"
  exit 1
fi
expected="$(required_version "$reference")"

check() {
  local name="$1" file="$2" reason actual
  reason="$(unreadable_reason "$file")"
  if [ -n "$reason" ]; then
    fail "${name}: ${reason}"
    return
  fi
  actual="$(required_version "$file")"
  if [ "$actual" != "$expected" ]; then
    fail "${name}: pide postgres ${actual} y edugo-dev-environment/test pide ${expected}"
  fi
}

check "edugo-dev-environment/migrator" "$ROOT/migrator/go.mod"
for api in academic identity learning platform; do
  check "edugo-api-${api}" "$SIBLINGS/edugo-api-${api}/go.mod"
done

if [ "$failures" -gt 0 ]; then
  echo "✗ Candado del esquema: ${failures} en rojo. Las cuatro APIs y migrator/ piden la misma versión que test/." >&2
  exit 1
fi
echo "✓ Candado del esquema: las cuatro APIs y migrator/ piden postgres ${expected}"
