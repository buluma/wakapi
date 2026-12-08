package main

/*
--------------------------------------------------------------------------------------------
A one-off script to normalise the editor and ai_model of existing AI heartbeats (WAKA-119).
--------------------------------------------------------------------------------------------

Heartbeats imported from wakatime.com, or stored by older versions of Wakapi, have the AI model family as their editor (e.g. "Gpt")
and no or only a family as their ai_model (e.g. "Opus"). This script takes editor and model from each heartbeat's user agent,
the same way new heartbeats are handled at ingest (see utils.NormalizeAIAttribution):
- ai_model becomes the canonical model id (e.g. "claude-opus-5-5"), or the lower-cased family when the user agent has no model; a specific ai_model is never overwritten
- editor becomes the tool parsed from the user agent, only where it was the model family

It is a dry run by default and only prints what would change. Back up the database before running it with -apply.
Afterwards, durations and summaries still hold the old values; regenerate them to see the change in the dashboard.

Usage:
------
go run normalise_ai_model.go -config ../config.yml           # dry run
go run normalise_ai_model.go -config ../config.yml -apply    # write changes

The database is the one configured in the given Wakapi config file, which can be overridden by the usual environment variables (e.g. WAKAPI_DB_TYPE=sqlite3 WAKAPI_DB_NAME=/path/to/wakapi.db).
*/

import (
	"cmp"
	"flag"
	"fmt"
	"log"
	"os"
	"slices"
	"text/tabwriter"

	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/models"
	"github.com/muety/wakapi/utils"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const aiHeartbeatsCondition = "category = ? or coalesce(ai_model, '') <> ''"

type heartbeatGroup struct {
	Editor    string
	AIModel   string
	UserAgent string
	Count     int64
}

type change struct {
	oldEditor, oldAIModel, newEditor, newAIModel string
}

func main() {
	configFlag := flag.String("config", "config.yml", "wakapi config file location")
	applyFlag := flag.Bool("apply", false, "write changes (default: dry run)")
	flag.Parse()

	if _, err := os.Stat(*configFlag); err != nil {
		log.Fatalf("config file %s not found: %v", *configFlag, err)
	}
	cfg := config.Load(*configFlag, "")
	config.Set(cfg)

	db, err := gorm.Open(cfg.Db.GetDialector(), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		log.Fatalln("failed to open database", err)
	}
	if sqlDb, err := db.DB(); err == nil {
		defer sqlDb.Close()
	}

	var groups []*heartbeatGroup
	if err := db.Model(&models.Heartbeat{}).
		Select("coalesce(editor, '') as editor, coalesce(ai_model, '') as ai_model, coalesce(user_agent, '') as user_agent, count(*) as count").
		Where(aiHeartbeatsCondition, models.HeartbeatCategoryAiCoding).
		Group("coalesce(editor, ''), coalesce(ai_model, ''), coalesce(user_agent, '')").
		Scan(&groups).Error; err != nil {
		log.Fatalln("failed to read heartbeats", err)
	}

	counts := make(map[change]int64)
	var total, changed int64
	err = db.Transaction(func(tx *gorm.DB) error {
		for _, g := range groups {
			total += g.Count
			newEditor, newAIModel := utils.NormalizeAIAttribution(g.Editor, g.AIModel, g.UserAgent)
			if newEditor != g.Editor {
				newEditor = models.CanonicalName(newEditor, models.SummaryEditor)
			}
			if newEditor == g.Editor && newAIModel == g.AIModel {
				continue
			}

			counts[change{g.Editor, g.AIModel, newEditor, newAIModel}] += g.Count
			changed += g.Count
			if !*applyFlag {
				continue
			}

			result := tx.Model(&models.Heartbeat{}).
				Where("coalesce(editor, '') = ? and coalesce(ai_model, '') = ? and coalesce(user_agent, '') = ?", g.Editor, g.AIModel, g.UserAgent).
				Where(aiHeartbeatsCondition, models.HeartbeatCategoryAiCoding).
				Updates(map[string]any{"editor": newEditor, "ai_model": newAIModel})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != g.Count {
				return fmt.Errorf("expected to update %d heartbeats of user agent %q, but updated %d", g.Count, g.UserAgent, result.RowsAffected)
			}
		}
		return nil
	})
	if err != nil {
		log.Fatalln("failed to update heartbeats, nothing written", err)
	}

	printChanges(counts)
	fmt.Printf("\n%d of %d AI heartbeats %s\n", changed, total, map[bool]string{true: "updated", false: "would be updated (dry run, nothing written, pass -apply to write)"}[*applyFlag])
}

func printChanges(counts map[change]int64) {
	changes := make([]change, 0, len(counts))
	for c := range counts {
		changes = append(changes, c)
	}
	slices.SortFunc(changes, func(a, b change) int {
		return cmp.Or(cmp.Compare(counts[b], counts[a]), cmp.Compare(a.oldEditor, b.oldEditor), cmp.Compare(a.oldAIModel, b.oldAIModel), cmp.Compare(a.newEditor, b.newEditor), cmp.Compare(a.newAIModel, b.newAIModel))
	})

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "COUNT\tOLD EDITOR\tOLD AI_MODEL\t\tNEW EDITOR\tNEW AI_MODEL")
	for _, c := range changes {
		fmt.Fprintf(w, "%d\t%s\t%s\t->\t%s\t%s\n", counts[c], c.oldEditor, c.oldAIModel, c.newEditor, c.newAIModel)
	}
	w.Flush()
}
