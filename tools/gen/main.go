package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gorm.io/driver/postgres"
	"gorm.io/gen"
	"gorm.io/gorm"
)

const queryOutPath = "../../internal/infrastructure/db/query"

var queryDBResolverMethods = regexp.MustCompile(`func \(q \*Query\) ReadDB\(\) \*Query {
	return q\.clone\(q\.db\.Clauses\(dbresolver\.Read\)\)
}

func \(q \*Query\) WriteDB\(\) \*Query {
	return q\.clone\(q\.db\.Clauses\(dbresolver\.Write\)\)
}`)

var doReadDBMethod = regexp.MustCompile(`func \((\w+) ([A-Za-z0-9_]+Do)\) ReadDB\(\) \*[A-Za-z0-9_]+Do {
	return \w+\.Clauses\(dbresolver\.Read\)
}`)

var doWriteDBMethod = regexp.MustCompile(`func \((\w+) ([A-Za-z0-9_]+Do)\) WriteDB\(\) \*[A-Za-z0-9_]+Do {
	return \w+\.Clauses\(dbresolver\.Write\)
}`)

func main() {
	dsn := os.Getenv("GEN_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		fail("GEN_DATABASE_URL or DATABASE_URL is required")
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		fail("open database: %v", err)
	}

	g := gen.NewGenerator(gen.Config{
		OutPath:      queryOutPath,
		ModelPkgPath: "model",
	})

	g.UseDB(db)

	tableList, err := db.Migrator().GetTables()
	if err != nil {
		fail("get all tables: %v", err)
	}

	tableModels := make([]interface{}, 0, len(tableList))
	for _, tableName := range tableList {
		if strings.HasPrefix(tableName, "river_") {
			// River's own job-queue tables are managed exclusively through
			// the riverqueue/river client library (via its typed Go API),
			// not through gorm-gen generated queries, so skip them here.
			continue
		}
		if tableName == "clients" {
			// The clients table stores optional per-client Instagram
			// credentials (instagram_account_id, instagram_access_token,
			// instagram_token_expires_at) as nullable columns. Render
			// those specific fields as pointer types so the domain layer
			// can tell "not configured" apart from a real zero value,
			// without switching every other nullable column across the
			// schema to pointers too.
			tableModels = append(tableModels, g.GenerateModel(tableName, gen.FieldModify(nullableInstagramFields)))
			continue
		}
		if tableName == "generated_images" {
			// generated_images.post_draft_id is nullable: a freshly
			// generated image isn't linked to a post_drafts row until the
			// user taps "keep". Render it as *int64 so Create() can leave
			// it NULL instead of inserting the zero value 0, which would
			// violate the post_draft_id foreign key constraint.
			tableModels = append(tableModels, g.GenerateModel(tableName, gen.FieldModify(nullablePostDraftIDField)))
			continue
		}
		if tableName == "generated_videos" {
			// generated_videos.post_draft_id and generated_image_id are
			// both nullable for the same reason as
			// generated_images.post_draft_id above: a freshly generated
			// video isn't linked to a post_drafts row until the user
			// taps "keep", and generated_image_id can outlive/be
			// unlinked from its source image (ON DELETE SET NULL).
			tableModels = append(tableModels, g.GenerateModel(tableName, gen.FieldModify(nullableGeneratedVideoFields)))
			continue
		}
		if tableName == "video_projects" {
			// video_projects.client_id is nullable: a project can be a
			// standalone upload not attached to any client.
			tableModels = append(tableModels, g.GenerateModel(tableName, gen.FieldModify(nullableVideoProjectFields)))
			continue
		}
		if tableName == "post_drafts" {
			// post_drafts.scheduled_at/scheduled_chat_id/river_job_id are
			// nullable: they're only set once a draft is scheduled for
			// later publishing, not on every draft.
			tableModels = append(tableModels, g.GenerateModel(tableName, gen.FieldModify(nullablePostDraftSchedulingFields)))
			continue
		}
		if tableName == "web_login_tokens" {
			// web_login_tokens.used_at is nullable: it's only set once the
			// one-time Web UI login token has been redeemed.
			tableModels = append(tableModels, g.GenerateModel(tableName, gen.FieldModify(nullableWebLoginTokenFields)))
			continue
		}
		if tableName == "api_tokens" {
			// api_tokens.expires_at/last_used_at are nullable: tokens may
			// never expire and are only stamped once actually used.
			tableModels = append(tableModels, g.GenerateModel(tableName, gen.FieldModify(nullableAPITokenFields)))
			continue
		}
		if tableName == "users" {
			// users.referral_code and referred_by_user_id are nullable.
			// Render them as pointers so Create() leaves them NULL instead
			// of inserting "" / 0, which violates the unique referral_code
			// index and the referred_by_user_id foreign key.
			tableModels = append(tableModels, g.GenerateModel(tableName, gen.FieldModify(nullableUserReferralFields)))
			continue
		}
		tableModels = append(tableModels, g.GenerateModel(tableName))
	}

	g.ApplyBasic(tableModels...)
	g.Execute()

	if err := sanitizeGeneratedQuery(queryOutPath); err != nil {
		fail("sanitize generated query: %v", err)
	}
}

func fail(format string, args ...interface{}) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

// nullableInstagramFields renders the clients table's nullable Instagram,
// TikTok and LinkedIn credential columns as pointer types (instead of
// gen's default zero-value scalars) so repository code can distinguish
// "not configured" from a real zero value.
func nullableInstagramFields(f gen.Field) gen.Field {
	switch f.ColumnName {
	case "instagram_account_id", "instagram_access_token",
		"tiktok_open_id", "tiktok_access_token", "tiktok_refresh_token",
		"linkedin_person_urn", "linkedin_access_token":
		f.Type = "*string"
	case "instagram_token_expires_at", "tiktok_token_expires_at", "tiktok_refresh_token_expires_at", "tiktok_expiry_notified_at",
		"linkedin_token_expires_at":
		f.Type = "*time.Time"
	}
	return f
}

// nullablePostDraftIDField renders the generated_images table's nullable
// post_draft_id and cost_usd columns as pointer types (instead of gen's
// default zero-value scalars) so repository code can leave post_draft_id
// NULL until the image is attached to a saved post draft, and distinguish
// "cost unknown" from a real $0 cost.
func nullablePostDraftIDField(f gen.Field) gen.Field {
	switch f.ColumnName {
	case "post_draft_id":
		f.Type = "*int64"
	case "cost_usd":
		f.Type = "*float64"
	}
	return f
}

// nullablePostDraftSchedulingFields renders post_drafts' nullable scheduling
// columns as pointer types so repository code can tell "not scheduled" apart
// from a real zero value.
func nullablePostDraftSchedulingFields(f gen.Field) gen.Field {
	switch f.ColumnName {
	case "scheduled_at":
		f.Type = "*time.Time"
	case "scheduled_chat_id", "river_job_id":
		f.Type = "*int64"
	case "llm_provider":
		f.Type = "*string"
	case "cost_usd":
		f.Type = "*float64"
	}
	return f
}

// nullableWebLoginTokenFields renders the web_login_tokens table's nullable
// used_at column as a pointer type so repository code can tell "not yet
// redeemed" apart from a real zero value.
func nullableWebLoginTokenFields(f gen.Field) gen.Field {
	if f.ColumnName == "used_at" {
		f.Type = "*time.Time"
	}
	return f
}

// nullableAPITokenFields renders the api_tokens table's nullable
// expires_at and last_used_at columns as pointer types so repository code
// can tell "never expires"/"never used" apart from a real zero value.
func nullableAPITokenFields(f gen.Field) gen.Field {
	if f.ColumnName == "expires_at" || f.ColumnName == "last_used_at" {
		f.Type = "*time.Time"
	}
	return f
}

// nullableGeneratedVideoFields renders the generated_videos table's
// nullable post_draft_id, generated_image_id, and cost_usd columns as
// pointer types so repository code can leave them NULL until the video is
// attached to a saved post draft, when its source image has been deleted,
// or when the cost is unknown.
func nullableGeneratedVideoFields(f gen.Field) gen.Field {
	switch f.ColumnName {
	case "post_draft_id", "generated_image_id":
		f.Type = "*int64"
	case "cost_usd":
		f.Type = "*float64"
	}
	return f
}

func sanitizeGeneratedQuery(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}

		path := filepath.Join(dir, entry.Name())
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		updated := strings.ReplaceAll(string(content), "\n\t\"gorm.io/plugin/dbresolver\"\n", "\n")
		updated = queryDBResolverMethods.ReplaceAllString(updated, "func (q *Query) ReadDB() *Query {\n\treturn q\n}\n\nfunc (q *Query) WriteDB() *Query {\n\treturn q\n}")
		updated = doReadDBMethod.ReplaceAllString(updated, "func ($1 $2) ReadDB() *$2 {\n\treturn &$1\n}")
		updated = doWriteDBMethod.ReplaceAllString(updated, "func ($1 $2) WriteDB() *$2 {\n\treturn &$1\n}")

		if updated == string(content) {
			continue
		}

		if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
			return err
		}
	}

	return nil
}

// nullableVideoProjectFields renders video_projects.client_id as a pointer
// so standalone projects are inserted with NULL instead of 0 (which would
// violate the clients foreign key).
func nullableVideoProjectFields(f gen.Field) gen.Field {
	if f.ColumnName == "client_id" {
		f.Type = "*int64"
	}
	return f
}

// nullableUserReferralFields renders users' nullable referral columns as
// pointer types so new users are inserted with NULL rather than zero values.
func nullableUserReferralFields(f gen.Field) gen.Field {
	switch f.ColumnName {
	case "referral_code":
		f.Type = "*string"
	case "referred_by_user_id":
		f.Type = "*int64"
	}
	return f
}
