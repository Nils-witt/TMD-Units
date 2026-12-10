package audit_test

import (
	"crypto/rand"
	"testing"

	"nilswitt.dev/tmd-units/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-units/internal/infrastructure/postgres/postgrestest"
	"nilswitt.dev/tmd-units/internal/usecase/audit"
)

// TestRecordAndList needs a scratch PostgreSQL database in
// TEST_DATABASE_URL, e.g. postgres://app:app@localhost:5432/app_test?sslmode=disable.
func TestRecordAndList(t *testing.T) {
	t.Parallel()

	db := postgrestest.Open(t)

	s := audit.NewService(postgres.NewAuditStore(db))
	ctx := t.Context()

	// A unique target keeps reruns against the same database independent.
	target := rand.Text()

	actor := postgrestest.CreateUser(t, db, "audit-"+target)

	s.Record(ctx, audit.Entry{Action: audit.ActionUnitCreate, Actor: actor, TargetType: audit.TargetUnit, TargetID: target, TargetName: "Alpha"})
	s.Record(ctx, audit.Entry{Action: audit.ActionUnitUpdate, Actor: actor, TargetType: audit.TargetUnit, TargetID: target, TargetName: "Alpha", Details: map[string]any{"changed": []string{"name"}}})
	s.Record(ctx, audit.Entry{Action: audit.ActionUnitDelete, Actor: actor, TargetType: audit.TargetUnit, TargetID: target, TargetName: "Alpha", RemoteAddr: "192.0.2.1"})

	all, err := s.List(ctx, audit.Filter{TargetType: audit.TargetUnit, TargetID: target})
	if err != nil {
		t.Fatal(err)
	}

	if len(all) != 3 || all[0].Action != string(audit.ActionUnitDelete) || all[2].Action != string(audit.ActionUnitCreate) {
		t.Fatalf("got %+v, want delete, update, create", all)
	}

	if all[0].ActorID == nil || *all[0].ActorID != actor.ID || all[0].ActorName != actor.Username || all[0].RemoteAddr != "192.0.2.1" {
		t.Errorf("got actor %v %q from %q, want %d %q from 192.0.2.1", all[0].ActorID, all[0].ActorName, all[0].RemoteAddr, actor.ID, actor.Username)
	}

	if changed, _ := all[1].Details["changed"].([]any); len(changed) != 1 || changed[0] != "name" {
		t.Errorf("got details %v, want changed [name]", all[1].Details)
	}

	page, err := s.List(ctx, audit.Filter{TargetID: target, Limit: 1, BeforeID: all[0].ID})
	if err != nil {
		t.Fatal(err)
	}

	if len(page) != 1 || page[0].ID != all[1].ID {
		t.Errorf("got %+v, want only the update", page)
	}

	byAction, err := s.List(ctx, audit.Filter{TargetID: target, Action: audit.ActionUnitCreate, ActorID: actor.ID})
	if err != nil {
		t.Fatal(err)
	}

	if len(byAction) != 1 || byAction[0].ID != all[2].ID {
		t.Errorf("got %+v, want only the create", byAction)
	}

	// Deleting the actor keeps their entries under their name.
	if _, err := db.Exec(ctx, `DELETE FROM users WHERE id = $1`, actor.ID); err != nil {
		t.Fatal(err)
	}

	all, err = s.List(ctx, audit.Filter{TargetID: target})
	if err != nil {
		t.Fatal(err)
	}

	if len(all) != 3 || all[0].ActorID != nil || all[0].ActorName != actor.Username {
		t.Errorf("got actor %v %q after deleting them, want nil %q", all[0].ActorID, all[0].ActorName, actor.Username)
	}
}
