// Command accessaudit lists the tasks whose readers change under the rule "a task
// is never wider than its project", so the change can be looked at before it
// ships. Read-only: it writes nothing and creates no indexes.
//
//	go run ./cmd/accessaudit -conf=/etc/conf/opscore.yml
//
// Until now a task read at the wider of its own level and its project's. Now its
// own level is capped by the project's and an empty one inherits it, so a task
// whose own level differs from its project's loses readers. An empty own level
// reads the same under both rules, and the project's circle only ever adds
// readers, so neither is listed.
//
// Second, who loses management under the rule "the responsible hold the rights,
// authorship gives none": authors of live tasks and of projects they aren't
// responsible for. A chief over the unit keeps their rights through the unit; the
// org tree isn't read here, so they show up too. And how many live tasks give the
// rights of the responsible to people who had less.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/config"
	"github.com/ruslan-hut/ops-core/api/internal/mongox"
	"github.com/ruslan-hut/ops-core/api/internal/projects"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func main() {
	confPath := flag.String("conf", "config.yml", "path to YAML config file")
	flag.Parse()
	cfg := config.MustLoad(*confPath)

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	client, err := mongox.Connect(ctx, cfg.Mongo.URI, cfg.Mongo.Database)
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer func() { _ = client.Disconnect(context.Background()) }()

	cur, err := client.DB.Collection("projects").Find(ctx, bson.M{})
	if err != nil {
		log.Fatalf("projects: %v", err)
	}
	var ps []projects.Project
	if err := cur.All(ctx, &ps); err != nil {
		log.Fatalf("projects: %v", err)
	}
	byID := make(map[string]projects.Project, len(ps))
	for _, p := range ps {
		byID[p.ID] = p
	}

	cur, err = client.DB.Collection("tasks").Find(ctx, bson.M{
		"linked_project_id": bson.M{"$nin": bson.A{nil, ""}},
		"visibility":        bson.M{"$nin": bson.A{nil, ""}},
		"restricted":        bson.M{"$ne": true},
	})
	if err != nil {
		log.Fatalf("tasks: %v", err)
	}
	var ts []tasks.Task
	if err := cur.All(ctx, &ts); err != nil {
		log.Fatalf("tasks: %v", err)
	}

	out := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(out, "TASK\tSTATUS\tOWN\tPROJECT\tPROJECT LEVEL\tNOW READS AT\tTITLE")
	n := 0
	for _, t := range ts {
		p, ok := byID[t.LinkedProjectID]
		if !ok || t.Visibility == p.Visibility {
			continue
		}
		wider := t.Visibility
		if auth.WiderVisibility(p.Visibility, wider) {
			wider = p.Visibility
		}
		now := auth.EffectiveVisibility(t.Visibility, p.Visibility, true)
		if now == wider {
			continue
		}
		n++
		fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, t.Status, t.Visibility, p.Name, level(p.Visibility), level(now), t.Title)
	}
	_ = out.Flush()
	fmt.Printf("\n%d task(s) lose readers\n", n)

	cur, err = client.DB.Collection("tasks").Find(ctx, bson.M{
		"status":     bson.M{"$nin": bson.A{tasks.StatusClosed, tasks.StatusArchived}},
		"deleted_at": nil,
	})
	if err != nil {
		log.Fatalf("live tasks: %v", err)
	}
	var live []tasks.Task
	if err := cur.All(ctx, &live); err != nil {
		log.Fatalf("live tasks: %v", err)
	}
	fmt.Println("\nAUTHORS WHO LOSE MANAGEMENT OF A LIVE TASK")
	out = tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(out, "TASK\tSTATUS\tAUTHOR\tRESPONSIBLE\tREVIEWER\tTITLE")
	lost, gained := 0, 0
	for _, t := range live {
		z := tasks.Zone(t)
		if len(z.Responsible) > 0 {
			gained++
		}
		if len(z.Responsible) == 0 || !strings.Contains(t.CreatedBy, "@") || slices.ContainsFunc(z.Responsible, func(e string) bool { return strings.EqualFold(e, t.CreatedBy) }) {
			continue
		}
		lost++
		reviewer := "-"
		if t.Reviewer != nil {
			reviewer = t.Reviewer.Email
		}
		fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, t.Status, t.CreatedBy, strings.Join(z.Responsible, ","), reviewer, t.Title)
	}
	_ = out.Flush()
	fmt.Printf("\n%d live task(s) leave their author without management; %d live task(s) give their responsible the full rights\n", lost, gained)

	fmt.Println("\nAUTHORS WHO LOSE A PROJECT")
	out = tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(out, "PROJECT\tAUTHOR\tRESPONSIBLE")
	lostProjects := 0
	for _, p := range ps {
		z := p.Zone()
		if len(z.Responsible) == 0 || !strings.Contains(p.CreatedBy, "@") || slices.ContainsFunc(z.Responsible, func(e string) bool { return strings.EqualFold(e, p.CreatedBy) }) {
			continue
		}
		lostProjects++
		fmt.Fprintf(out, "%s\t%s\t%s\n", p.Name, p.CreatedBy, strings.Join(z.Responsible, ","))
	}
	_ = out.Flush()
	fmt.Printf("\n%d project(s) leave their author without management\n", lostProjects)
}

// level names the empty level, which a table would otherwise leave blank.
func level(v string) string {
	if v == "" {
		return "department"
	}
	return v
}
