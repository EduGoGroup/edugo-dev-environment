#!/usr/bin/env bash
# Prueba del candado del esquema con go.mod de mentira: muerde ante cada caso rojo, con su motivo, y
# deja pasar lo legítimo.
set -euo pipefail

SCRIPT="$(cd "$(dirname "$0")" && pwd)/check-schema-version.sh"
MODULE="github.com/EduGoGroup/edugo-infrastructure/postgres"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

DEV="$WORK/edugo-dev-environment"
failures=0

write_mod() { # <go.mod> <versión>
  mkdir -p "$(dirname "$1")"
  printf 'module example.test/fake\n\nrequire (\n\t%s %s\n\tgithub.com/EduGoGroup/edugo-shared/common v0.900.7\n)\n' \
    "$MODULE" "$2" > "$1"
}

# Todos iguales, en v0.900.73.
reset_tree() {
  rm -rf "${WORK:?}"/edugo-*
  write_mod "$DEV/test/go.mod" v0.900.73
  write_mod "$DEV/migrator/go.mod" v0.900.73
  for api in academic identity learning platform; do
    write_mod "$WORK/edugo-api-${api}/go.mod" v0.900.73
  done
}

expect() { # <caso> <rc esperado> <texto que tiene que salir>
  local output rc=0
  output="$(bash "$SCRIPT" "$DEV" 2>&1)" || rc=$?
  if [ "$rc" -ne "$2" ] || ! grep -qF -- "$3" <<< "$output"; then
    echo "✗ ${1}: rc=${rc} (se esperaba ${2}, con «${3}»)" >&2
    echo "$output" >&2
    failures=$((failures + 1))
  else
    echo "  ✓ ${1}"
  fi
}

reset_tree
expect "todas iguales" 0 "piden postgres v0.900.73"

reset_tree
printf 'module example.test/fake\n\nrequire %s v0.900.73 // indirect\n' "$MODULE" > "$WORK/edugo-api-identity/go.mod"
expect "require de una sola línea y con comentario" 0 "piden postgres v0.900.73"

reset_tree
write_mod "$WORK/edugo-api-platform/go.mod" v0.900.34
expect "una API atrasada" 1 "edugo-api-platform: pide postgres v0.900.34 y edugo-dev-environment/test pide v0.900.73"

reset_tree
write_mod "$WORK/edugo-api-learning/go.mod" v0.900.74
expect "una API adelantada" 1 "edugo-api-learning: pide postgres v0.900.74 y edugo-dev-environment/test pide v0.900.73"

reset_tree
write_mod "$WORK/edugo-api-academic/go.mod" v0.900.67
write_mod "$WORK/edugo-api-platform/go.mod" v0.900.34
expect "dos atrasadas: se dicen las dos" 1 "2 en rojo"

reset_tree
write_mod "$DEV/migrator/go.mod" v0.900.72
expect "migrator atrasado" 1 "edugo-dev-environment/migrator: pide postgres v0.900.72"

reset_tree
rm -rf "$WORK/edugo-api-identity"
expect "falta un repo hermano" 1 "edugo-api-identity: no existe"

reset_tree
printf 'module example.test/fake\n\n// %s v0.900.73\n' "$MODULE" > "$WORK/edugo-api-academic/go.mod"
expect "la línea no está (solo en un comentario)" 1 "edugo-api-academic: no pide ${MODULE}"

reset_tree
printf 'module example.test/fake\n' > "$DEV/test/go.mod"
expect "test/ sin la línea" 1 "edugo-dev-environment/test: no pide"

if [ "$failures" -gt 0 ]; then
  echo "✗ Prueba del candado del esquema: ${failures} casos fallan" >&2
  exit 1
fi
echo "✓ Prueba del candado del esquema: 9 casos"
