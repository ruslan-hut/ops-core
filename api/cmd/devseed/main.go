// Command devseed fills a local database with a small, believable demo org so
// the UI can be opened and clicked through without a 1C push behind it.
//
// It is a development tool and lives outside the boot path on purpose. The
// production seed (internal/mongox/seed) creates exactly one admin and nothing
// else; growing it with demo users would mean a flag whose wrong value ships
// fake people to production. A separate binary cannot be switched on by
// accident — someone has to run it.
//
//	go run ./cmd/devseed -conf=config.yml
//
// Re-running is safe: every write is an upsert on a fixed id, so the demo org
// converges on the same shape instead of accumulating copies. Use -reset to
// also drop the demo users' tasks first and recreate them.
//
// What it creates:
//
//	Марина Дорош   chief@opscore.local  — heads Marketing, sees the team
//	Тарас Демчук   user@opscore.local   — marketing specialist, reads the department's work
//	Олена Коваль   lead@opscore.local   — team lead of SMM, a підрозділ of Marketing
//	Ігор Савчук    smm@opscore.local    — SMM manager, in that підрозділ
//	OpsCore Admin   admin@opscore.local  — system admin
//
// All of them share the password in DemoPassword.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/config"
	"github.com/ruslan-hut/ops-core/api/internal/mongox"
	"github.com/ruslan-hut/ops-core/api/internal/orgstructure"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// DemoPassword is shared by every seeded account. Long enough to pass
// auth.MinPasswordLen and obviously not a secret, which is the point: this
// data must never be mistaken for real.
const DemoPassword = "opscore123"

// Fixed ids. Stable across runs so re-seeding updates rows rather than
// creating a second copy of the same department.
const (
	unitMarketing  = "demo-unit-marketing"
	unitMktChief   = "demo-pos-marketing-chief"
	unitMktSpec    = "demo-pos-marketing-spec"
	unitSMM        = "demo-unit-marketing-smm"
	unitSMMLead    = "demo-pos-smm-lead"
	unitSMMManager = "demo-pos-smm-manager"
	refLead        = "demo-emp-smm-lead"
	refSMM         = "demo-emp-smm-manager"
	emailLead      = "lead@opscore.local"
	emailSMM       = "smm@opscore.local"
	refChief       = "demo-emp-chief"
	refEmployee    = "demo-emp-specialist"
	refAdmin       = "demo-emp-admin"
	emailChief     = "chief@opscore.local"
	emailEmployee  = "user@opscore.local"
	emailAdmin     = "admin@opscore.local"
	demoTaskPrefix = "demo-task-"
)

func main() {
	confPath := flag.String("conf", "config.yml", "path to YAML config file")
	reset := flag.Bool("reset", false, "delete the demo tasks before recreating them")
	force := flag.Bool("force", false, "allow running against a non-local env (you asked for it)")
	flag.Parse()

	cfg := config.MustLoad(*confPath)
	// The guard is the whole reason this is safe to keep in the repo: a demo
	// org in production would be indistinguishable from a compromised account
	// list, and the password is printed in this file.
	if cfg.Env != "local" && !*force {
		log.Fatalf("devseed: refusing to run with env=%q (pass -force if you really mean it)", cfg.Env)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	client, err := mongox.Connect(ctx, cfg.Mongo.URI, cfg.Mongo.Database)
	if err != nil {
		log.Fatalf("devseed: mongo connect: %v", err)
	}
	defer func() { _ = client.Disconnect(context.Background()) }()
	db := client.DB

	if err := mongox.EnsureIndexes(ctx, db); err != nil {
		log.Fatalf("devseed: indexes: %v", err)
	}
	if err := seedOrg(ctx, db); err != nil {
		log.Fatalf("devseed: org: %v", err)
	}
	if err := seedUsers(ctx, db); err != nil {
		log.Fatalf("devseed: users: %v", err)
	}
	if err := seedTasks(ctx, db, *reset); err != nil {
		log.Fatalf("devseed: tasks: %v", err)
	}

	fmt.Fprintf(os.Stdout, `
devseed: done — database %q

  chief     %s   heads Marketing (manages the whole department)
  employee  %s   marketing specialist (reads the department's work)
  team lead %s   leads SMM, a subdivision of Marketing
  smm       %s   SMM manager, in that subdivision
  admin     %s   system admin

  password  %s   (all of them)

Start the API and the web app, then sign in at http://localhost:4200
`, cfg.Mongo.Database, emailChief, emailEmployee, emailLead, emailSMM, emailAdmin, DemoPassword)
}

// ---------- org structure ----------

// seedOrg writes the units and assignments a 1C push would have sent.
//
// The shape is the minimum that produces a real chief: a department, a
// position inside it flagged Руководитель, a second ordinary position, and an
// actual assignment for each person. orgstructure.Build derives the rest —
// who heads what, whose scope covers whom — so there is nothing else to set.
func seedOrg(ctx context.Context, db *mongo.Database) error {
	now := time.Now().UTC()
	units := []orgstructure.Unit{
		{
			ID: unitMarketing, ParentID: "", Name: "Відділ маркетингу",
			Kind: orgstructure.KindDepartment, Active: true, SyncedAt: now,
		},
		{
			ID: unitMktChief, ParentID: unitMarketing, Name: "Керівник відділу маркетингу",
			Kind: orgstructure.KindPosition, IsChiefPosition: true, Active: true, SyncedAt: now,
		},
		{
			ID: unitMktSpec, ParentID: unitMarketing, Name: "Маркетолог",
			Kind: orgstructure.KindPosition, Active: true, SyncedAt: now,
		},
		// A підрозділ: a row inside the department with posts of its own,
		// one of them a team lead's (`Тимлид`).
		{
			ID: unitSMM, ParentID: unitMarketing, Name: "SMM",
			Kind: orgstructure.KindPosition, Active: true, SyncedAt: now,
		},
		{
			ID: unitSMMLead, ParentID: unitSMM, Name: "Тімлід SMM",
			Kind: orgstructure.KindPosition, IsTeamLeadPosition: true, Active: true, SyncedAt: now,
		},
		{
			ID: unitSMMManager, ParentID: unitSMM, Name: "SMM-менеджер",
			Kind: orgstructure.KindPosition, Active: true, SyncedAt: now,
		},
	}
	coll := db.Collection("org_units")
	for _, u := range units {
		if _, err := coll.ReplaceOne(ctx, bson.M{"_id": u.ID}, u,
			options.Replace().SetUpsert(true)); err != nil {
			return fmt.Errorf("unit %s: %w", u.ID, err)
		}
	}

	assignments := []orgstructure.Assignment{
		{
			ID:          orgstructure.AssignmentID(refChief, unitMktChief),
			EmployeeRef: refChief, PositionRef: unitMktChief,
			Actual: true, Period: now, SyncedAt: now,
		},
		{
			ID:          orgstructure.AssignmentID(refEmployee, unitMktSpec),
			EmployeeRef: refEmployee, PositionRef: unitMktSpec,
			Actual: true, Period: now, SyncedAt: now,
		},
		{
			ID:          orgstructure.AssignmentID(refLead, unitSMMLead),
			EmployeeRef: refLead, PositionRef: unitSMMLead,
			Actual: true, Period: now, SyncedAt: now,
		},
		{
			ID:          orgstructure.AssignmentID(refSMM, unitSMMManager),
			EmployeeRef: refSMM, PositionRef: unitSMMManager,
			Actual: true, Period: now, SyncedAt: now,
		},
	}
	acoll := db.Collection("onec_assignments")
	for _, a := range assignments {
		if _, err := acoll.ReplaceOne(ctx, bson.M{"_id": a.ID}, a,
			options.Replace().SetUpsert(true)); err != nil {
			return fmt.Errorf("assignment %s: %w", a.ID, err)
		}
	}
	log.Printf("devseed: org — %d units, %d assignments", len(units), len(assignments))
	return nil
}

// ---------- users ----------

// seedUsers upserts the demo accounts.
//
// The admin gets ExtraUnits rather than a position: 1C's departments are flat
// siblings with no company-wide root, so an admin who should see everything is
// granted the departments explicitly — the same mechanism a real CEO account
// uses. Documented on auth.User.ExtraUnits.
func seedUsers(ctx context.Context, db *mongo.Database) error {
	hash, err := auth.HashPassword(DemoPassword)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	now := time.Now().UTC()

	people := []auth.User{
		{
			ID: refChief, Email: emailChief, Name: "Марина Дорош",
			SystemRole: auth.SysUser, OneCRef: refChief,
			AccountState: auth.AccountActive, PinHash: hash,
			Position: "Керівник відділу маркетингу", Department: "Відділ маркетингу",
			CreatedAt: now,
		},
		{
			ID: refEmployee, Email: emailEmployee, Name: "Тарас Демчук",
			SystemRole: auth.SysUser, OneCRef: refEmployee,
			AccountState: auth.AccountActive, PinHash: hash,
			Position: "Маркетолог", Department: "Відділ маркетингу",
			ManagerEmail: emailChief, CreatedAt: now,
		},
		{
			ID: refLead, Email: emailLead, Name: "Олена Коваль",
			SystemRole: auth.SysUser, OneCRef: refLead,
			AccountState: auth.AccountActive, PinHash: hash,
			Position: "Тімлід SMM", Department: "Відділ маркетингу",
			ManagerEmail: emailChief, CreatedAt: now,
		},
		{
			ID: refSMM, Email: emailSMM, Name: "Ігор Савчук",
			SystemRole: auth.SysUser, OneCRef: refSMM,
			AccountState: auth.AccountActive, PinHash: hash,
			Position: "SMM-менеджер", Department: "Відділ маркетингу",
			ManagerEmail: emailChief, CreatedAt: now,
		},
		{
			ID: refAdmin, Email: emailAdmin, Name: "OpsCore Admin",
			SystemRole: auth.SysAdmin, OneCRef: refAdmin,
			AccountState: auth.AccountActive, PinHash: hash,
			ExtraUnits: []string{unitMarketing},
			CreatedAt:  now,
		},
	}

	coll := db.Collection("users")
	for _, u := range people {
		// Replace rather than patch: a half-updated demo account (old hash,
		// new name) is harder to reason about than a clean overwrite, and
		// nothing here is worth preserving between runs.
		if _, err := coll.ReplaceOne(ctx, bson.M{"_id": u.ID}, u,
			options.Replace().SetUpsert(true)); err != nil {
			// A leftover row with the same email but a different _id (e.g.
			// the bootstrap admin) trips the unique email index. Say so
			// plainly rather than dumping the driver's error.
			if mongo.IsDuplicateKeyError(err) {
				return fmt.Errorf("user %s: another account already uses this email — remove it first", u.Email)
			}
			return fmt.Errorf("user %s: %w", u.Email, err)
		}
	}
	log.Printf("devseed: users — %d accounts", len(people))
	return nil
}

// ---------- tasks ----------

func seedTasks(ctx context.Context, db *mongo.Database, reset bool) error {
	coll := db.Collection("tasks")
	if reset {
		res, err := coll.DeleteMany(ctx, bson.M{"_id": bson.M{"$regex": "^" + demoTaskPrefix}})
		if err != nil {
			return fmt.Errorf("reset: %w", err)
		}
		log.Printf("devseed: tasks — removed %d existing demo tasks", res.DeletedCount)
	}

	chief := tasks.Person{Email: emailChief, Name: "Марина Дорош"}
	employee := tasks.Person{Email: emailEmployee, Name: "Тарас Демчук"}
	now := time.Now().UTC()
	day := func(n int) *time.Time { t := now.AddDate(0, 0, n); return &t }

	demo := []tasks.Task{
		{
			ID:              demoTaskPrefix + "landing",
			Title:           "Оновити лендінг весняної колекції",
			Why:             "Поточна сторінка не конвертує трафік з Instagram",
			SuccessCriteria: "Конверсія в заявку ≥ 4% на тижні після запуску",
			Status:          tasks.StatusInProgress,
			Priority:        tasks.PriorityHigh,
			Deadline:        day(3),
			// A task with time already on it, so the panel has something to
			// show before anyone clicks the stopwatch.
			TimeEntries: []tasks.TimeEntry{
				{
					ID: demoTaskPrefix + "te-1", Author: emailEmployee, Name: employee.Name,
					Minutes: 95, Comment: "Зібрав структуру і тексти для першого екрана",
					Source:    tasks.TimeSourceTimer,
					StartedAt: day(-2), EndedAt: day(-2), At: now.AddDate(0, 0, -2),
				},
				{
					ID: demoTaskPrefix + "te-2", Author: emailEmployee, Name: employee.Name,
					Minutes: 40, Comment: "Правки після рев'ю",
					Source: tasks.TimeSourceManual, At: now.AddDate(0, 0, -1),
				},
			},
			TimeSpentMinutes: 135,
			Responsible:      []tasks.Person{employee},
			IsUnpacked:       true,
			HowTo:            "Макет у Figma, копірайт узгоджений, збірка на Webflow",
			ReportTo:         emailChief,
		},
		{
			ID:              demoTaskPrefix + "report",
			Title:           "Звіт по рекламних кампаніях за місяць",
			Why:             "Треба рішення, які кампанії масштабувати в наступному місяці",
			SuccessCriteria: "Таблиця з CPL по кожному каналу + рекомендація",
			Status:          tasks.StatusAwaitingStart,
			Priority:        tasks.PriorityMedium,
			Deadline:        day(6),
			Responsible:     []tasks.Person{employee},
		},
		// Handed to Тарас by Марина and waiting for him to accept it, so the
		// acceptance step can be looked at without walking it first.
		{
			ID:              demoTaskPrefix + "accept",
			Title:           "Порівняти підрядників на зйомку відео",
			Why:             "Поточний підрядник зриває строки",
			SuccessCriteria: "Таблиця з трьох підрядників: ціна, строки, портфоліо",
			Status:          tasks.StatusAwaitingAcceptance,
			Priority:        tasks.PriorityMedium,
			Deadline:        day(5),
			Responsible:     []tasks.Person{employee},
			Acceptance: []tasks.AcceptanceEvent{
				{Kind: tasks.AcceptanceSent, Round: 1, By: emailChief, ByName: chief.Name, At: now.Add(-2 * time.Hour)},
			},
		},
		{
			ID:              demoTaskPrefix + "brief",
			Title:           "Підготувати бриф для фотосесії",
			Why:             "Знімальний день заброньований, без брифу команда простоює",
			SuccessCriteria: "Бриф погоджений з продакшном за 3 дні до зйомки",
			Status:          tasks.StatusInProgress,
			Priority:        tasks.PriorityCritical,
			Deadline:        day(1),
			Responsible:     []tasks.Person{chief},
		},
		{
			ID:              demoTaskPrefix + "newsletter",
			Title:           "Розсилка про новий сервіс догляду",
			Why:             "База підписників не отримувала листів 6 тижнів",
			SuccessCriteria: "Open rate ≥ 25%",
			Status:          tasks.StatusClosed,
			Priority:        tasks.PriorityLow,
			Deadline:        day(-4),
			Responsible:     []tasks.Person{employee},
			TimeEntries: []tasks.TimeEntry{
				{
					ID: demoTaskPrefix + "te-3", Author: emailEmployee, Name: employee.Name,
					Minutes: 180, Comment: "Верстка листа і сегментація бази",
					Source: tasks.TimeSourceManual, At: now.AddDate(0, 0, -5),
				},
			},
			TimeSpentMinutes: 180,
		},

		// SMM's work: the team lead manages it, Тарас reads it from another
		// part of the department.
		{
			ID:              demoTaskPrefix + "smm-plan",
			Title:           "Контент-план Instagram на тиждень",
			Why:             "Без плану пости виходять хаотично",
			SuccessCriteria: "7 постів і 3 сторіс узгоджено до понеділка",
			Status:          tasks.StatusInProgress,
			Priority:        tasks.PriorityMedium,
			Deadline:        day(2),
			Responsible:     []tasks.Person{{Email: emailSMM, Name: "Ігор Савчук"}},
			UnitID:          unitSMM,
		},

		// Two routing gaps, so the Today screen's team lens has something to
		// show. Without them that lens is empty in the demo org and cannot be
		// looked at — which matters more now that it is a lens someone has to
		// notice rather than a nav entry they can click.
		{
			ID:       demoTaskPrefix + "gap-owner",
			Title:    "Придумати офер для чорної п'ятниці",
			Status:   tasks.StatusDraft,
			Priority: tasks.PriorityMedium,
			// No responsible and no deadline: lands in "no responsible".
		},
		{
			ID:          demoTaskPrefix + "gap-deadline",
			Title:       "Оновити презентацію для партнерів",
			Status:      tasks.StatusDraft,
			Priority:    tasks.PriorityLow,
			Responsible: []tasks.Person{employee},
			// Has a person, no deadline: lands in "no deadline", where no
			// escalation could ever fire.
		},
	}

	for i := range demo {
		t := &demo[i]
		// Every demo task belongs to Marketing — the department itself unless it
		// names a підрозділ — which puts it in the chief's scope and the
		// department's reading and keeps it out of everyone else's.
		if t.UnitID == "" {
			t.UnitID = unitMarketing
		}
		t.CreatedBy = emailChief
		t.OwnerEmail = emailChief
		t.CreatedAt = now.AddDate(0, 0, -7)
		t.UpdatedAt = now
		t.OriginalDeadline = t.Deadline
		if t.Steps == nil {
			t.Steps = []tasks.Step{}
		}
		if t.Checkins == nil {
			t.Checkins = []tasks.Checkin{}
		}
		if t.Comments == nil {
			t.Comments = []tasks.Comment{}
		}
		if t.Escalations == nil {
			t.Escalations = []tasks.Escalation{}
		}
		if t.History == nil {
			t.History = []tasks.HistoryItem{}
		}
		if _, err := coll.ReplaceOne(ctx, bson.M{"_id": t.ID}, t,
			options.Replace().SetUpsert(true)); err != nil {
			return fmt.Errorf("task %s: %w", t.ID, err)
		}
	}
	log.Printf("devseed: tasks — %d demo tasks", len(demo))
	return nil
}
