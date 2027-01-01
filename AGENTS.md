# AGENTS.md — edugo-dev-environment

> Detalle local. Reglas globales del ecosistema en `../../AGENTS.md` (no las repitas).
> Guía operativa de comandos en `README.md`.

## Propósito

Ambiente de desarrollo de EduGo. Hoy la pieza activa es **`migrator/`**: migraciones de **PostgreSQL
(Neon)** + seeds E2E para levantar datos de prueba del ecosistema. (MongoDB fue retirado del
ecosistema — plan 037, D-037.11.)

La segunda pieza es **`test/`**: los tests de integración cross-API (identity, academic y platform
reales contra un Postgres de testcontainers).

## Estructura

```
edugo-dev-environment/
  migrator/    # migraciones Postgres + seeds E2E (cmd/, internal/{config,orchestrator,postgres,ontop,provision})
  test/        # tests de integración cross-API (módulo Go aparte; gate LOCAL, no de CI)
  scripts/     # el candado del esquema (check-schema-version.sh) y su prueba
  archived/    # material del ecosistema previo (no en uso) — ver archived/README.md
```

## Cómo usar

Toda la actividad sucede dentro de `migrator/`:

```bash
cd migrator
make help     # lista de comandos
```

Detalle de comandos y flujo en `README.md`.

**Escenarios on-top (plan 053 T5.2):** los cinco escenarios con usuarios no van por `--playground-v2`.
Flujo local en cinco pasos: `make docker-recreate`, arrancar `edugo-api-identity` con
`AUTH_IDENTITY_SYNC_ENABLED=true`, `make docker-provision-users P=<escenario>` (alta por API;
`cmd/provision_users`), `make docker-on-top P=<escenario>` (`migrator --on-top`, sin force) y dejar que
identity drene el outbox. Detalle en `migrator/README.md`. No hay targets cloud para el alta.

**La línea nueva de seed (AR-02.2, R-091):** `make docker-recreate-next` recrea la base `edugo_next` con
`migrator -seed-line=next` (`seeds/next` de infra: su contrato y su mundo, sin `system` ni `playground_v2`).
`make docker-recreate` y la base `edugo` no cambian. El flag excluye `--playground-v2`, `--on-top` y
`--seed-up-to-layer`. Detalle en `migrator/README.md`.

## `test/` es un gate local, no de CI

`test/go.mod` resuelve las cuatro APIs con `replace` a `../../edugo-api-{academic,identity,learning,platform}`: son
ejecutables, no librerías versionadas, y sus repos son privados. Por eso el módulo solo compila con los
repos hermanos clonados al lado, como en `EduBack/`. La CI de este repo no los clona, y el workflow
`cross-api-integration.yml` que lo intentaba se borró (plan 054, ola S.1; deuda 078): la integración
cross-API se corre en la Mac.

Desde la raíz de este repo:

```bash
make cross-api-check   # candado del esquema + gofmt + go vet + go build + govulncheck -test (sin Docker)
make cross-api-test    # los 12 paquetes de test/integration (Docker en marcha; varios minutos)
```

Lo que hacen por dentro, por si hay que correr un solo paquete:

```bash
cd test
GOWORK=off go vet -tags=integration,notest_swagger ./...
GOWORK=off ENABLE_INTEGRATION_TESTS=true RYUK_RECONNECTION_TIMEOUT=5m \
  go test -tags=integration,notest_swagger -count=1 -timeout=1200s -p 1 ./integration/...
```

- **El candado del esquema (AR-INFRA.3, R-254)** es el primer paso de `cross-api-check`: `scripts/check-schema-version.sh`
  lee en disco el `go.mod` de las cuatro APIs y el de `migrator/`, y sale en rojo si alguno no pide **exactamente** la
  versión de `edugo-infrastructure/postgres` que pide `test/go.mod`. Compilar `test/` no lo ve, porque Go resuelve a la
  versión más alta de todas. Subir `postgres` aquí pide subirlo también en las cuatro APIs, y primero en ellas. No ve
  una versión publicada que este repo todavía no pide. Su prueba es `scripts/test-check-schema-version.sh`.
- **`RYUK_RECONNECTION_TIMEOUT=5m`**: los paquetes comparten un contenedor limpiador (Ryuk) que por defecto se apaga a
  los 10 s sin clientes. Si enlazar el paquete siguiente dura justo eso, falla con «unexpected container status
  "removing"». Los limpiadores quedan vivos 5 minutos tras la corrida y se borran solos.

- **`next_line_routes` es el único paquete que migra con la línea nueva** (`roleflow.SetupLine(m, "next")`):
  recorre la tabla de rutas y permisos de la línea nueva contra identity, platform, learning y academic, con cuatro roles (`teacher`, `student`, `guardian` y `school_admin`). Los otros once siguen
  con `base`. Una HU que añade una ruta a la línea añade su fila a `routeTable`.
- **El tag `integration` es obligatorio.** Todos los paquetes lo llevan: sin él, `./...` no casa ningún
  paquete y `go vet`, `go build` y `govulncheck` pasan en vacío.
- **`GOWORK=off` siempre**: el `go.work` local enmascara las versiones del `go.mod`.
- Sin `ENABLE_INTEGRATION_TESTS=true` los tests salen con 0 sin ejecutar nada.
- Las APIs se compilan desde la rama que tengan en disco. Si cambia una firma de sus `cmd/builder` o el
  contrato de permisos del seed, este módulo se rompe sin que ninguna CI avise: córrelo al tocar el
  login, el contexto o los grants.

## Reglas locales clave

- Código en inglés; documentación y logs en español.
- **No tocar migraciones ni seeds sin confirmar** (regla global del ecosistema): cambian datos compartidos.
- UTC en BD y transporte; zona local solo al renderizar.
