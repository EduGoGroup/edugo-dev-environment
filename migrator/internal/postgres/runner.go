package postgres

import (
	"database/sql"
	"fmt"
	"log"

	_ "github.com/lib/pq"

	postgresMigrations "github.com/EduGoGroup/edugo-infrastructure/postgres/migrations"

	"github.com/EduGoGroup/edugo-dev-environment/migrator/internal/config"
	"github.com/EduGoGroup/edugo-dev-environment/migrator/internal/ontop"
)

// Runner ejecuta las migraciones de PostgreSQL.
type Runner struct {
	cfg config.PostgresConfig
}

// New crea un nuevo Runner con la configuración dada.
func New(cfg config.PostgresConfig) *Runner {
	return &Runner{cfg: cfg}
}

// Status imprime el estado actual del schema sin modificar nada. seedLine es la
// línea contra la que se compara el hash de la fila de versión (vacío = la de
// hoy): una base de la línea nueva solo está «al día» si se pregunta con ella.
func (r *Runner) Status(seedLine string) error {
	db, err := r.connect()
	if err != nil {
		return err
	}
	defer r.closeDB(db)

	result, err := postgresMigrations.Status(db)
	if err != nil {
		return fmt.Errorf("no se pudo leer version de BD: %w", err)
	}

	fmt.Println("\n📊 Version actual en BD:")
	fmt.Printf("   Version:       %s\n", result.Version)
	fmt.Printf("   Content hash:  %s\n", result.ContentHash)
	fmt.Printf("   Execution ID:  %s\n", result.ExecutionID)

	needsForce := result.NeedsForce
	if seedLine != "" {
		needsForce = result.Version != postgresMigrations.SchemaVersion ||
			result.ContentHash != postgresMigrations.ExpectedContentHashForLine(seedLine)
	}

	if !needsForce {
		fmt.Println("\n✅ BD está actualizada - version y content hash coinciden")
	} else {
		fmt.Printf("\n⚠️  BD DESACTUALIZADA — esperado: v%s\n", postgresMigrations.SchemaVersion)
		fmt.Println("   Ejecuta FORCE_MIGRATION=true para actualizar")
	}
	return nil
}

// Run ejecuta las migraciones de PostgreSQL.
func (r *Runner) Run(force bool, seedUpToLayer string, playgroundV2 string, seedLine string) error {
	db, err := r.connect()
	if err != nil {
		return err
	}
	defer r.closeDB(db)

	fmt.Printf("✓ Conectado a PostgreSQL (user=%s)\n", r.cfg.User)

	result, err := postgresMigrations.Migrate(db, postgresMigrations.MigrateOptions{
		Force:         force,
		SeedUpToLayer: seedUpToLayer,
		PlaygroundV2:  playgroundV2,
		DBUser:        r.cfg.User,
		SeedLine:      seedLine,
	})
	if err != nil {
		return fmt.Errorf("error en migraciones PostgreSQL: %w", err)
	}

	if result.Skipped {
		if result.NeedsForce {
			fmt.Println("⚠️  PostgreSQL DESACTUALIZADO — usa FORCE_MIGRATION=true para recrear")
		} else {
			fmt.Println("✅ PostgreSQL actualizado - migraciones omitidas")
		}
	} else {
		fmt.Printf("✅ PostgreSQL migrado → Version: %s | Hash: %s | Execution: %s\n",
			result.Version, result.ContentHash, result.ExecutionID)
	}
	return nil
}

// ApplyOnTop aplica el escenario on-top name sobre la BD ya migrada, sin forzar.
func (r *Runner) ApplyOnTop(name string) error {
	db, err := r.connect()
	if err != nil {
		return err
	}
	defer r.closeDB(db)

	fmt.Printf("✓ Conectado a PostgreSQL (user=%s)\n", r.cfg.User)
	if err := ontop.Apply(db, name); err != nil {
		return fmt.Errorf("escenario on-top %q: %w", name, err)
	}
	fmt.Printf("✅ Escenario on-top %s aplicado; identity drena el outbox por su cuenta\n", name)
	return nil
}

func (r *Runner) connect() (*sql.DB, error) {
	db, err := sql.Open("postgres", r.cfg.ConnStr)
	if err != nil {
		return nil, fmt.Errorf("no se pudo conectar a PostgreSQL: %w", err)
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("no se pudo hacer ping a PostgreSQL: %w", err)
	}
	return db, nil
}

func (r *Runner) closeDB(db *sql.DB) {
	if err := db.Close(); err != nil {
		log.Printf("⚠️  Error cerrando conexión PostgreSQL: %v", err)
	}
}
