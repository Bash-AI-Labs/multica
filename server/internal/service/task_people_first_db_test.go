package service

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/internal/util"
)

// queuePeopleTestTask queues one run on a new agent and issue of the fixture
// runtime, so neither the agent cap nor issue serialization is under test.
func (f *claimDecisionFixture) queuePeopleTestTask(t *testing.T, name string, cols testutil.Cols) string {
	t.Helper()
	id := f.addRuntimeAgentWithTask(t, name)
	f.fx.Exec(t, `UPDATE agent_task_queue SET originator_source = $2, originator_user_id = $3, accountable_user_id = $3, priority = $4,
		created_at = now() - $5::int * interval '1 minute' WHERE id = $1`,
		id, cols["source"], cols["user"], cols["priority"], cols["age_minutes"])
	return id
}

func (f *claimDecisionFixture) claimIDs(t *testing.T, n int) []string {
	t.Helper()
	claimed, _, err := f.svc.ClaimTasksForRuntimes(context.Background(), []pgtype.UUID{f.runtimeID}, n)
	if err != nil {
		t.Fatalf("ClaimTasksForRuntimes: %v", err)
	}
	ids := make([]string, len(claimed))
	for i := range claimed {
		ids[i] = util.UUIDToString(claimed[i].ID)
	}
	return ids
}

// A person's fresh low-priority request starts before older urgent agent work.
// A mirrored GitHub comment is direct_human too, but its originator is an agent
// rather than a member, so it keeps its ordinary place.
func TestClaimStartsPeoplesRunsFirst(t *testing.T) {
	f := newClaimDecisionFixture(t, 5)
	agentWork := f.queuePeopleTestTask(t, "people-agent-work", testutil.Cols{"source": "delegation", "user": f.fx.UserID, "priority": 4, "age_minutes": 180})
	mirrored := f.queuePeopleTestTask(t, "people-mirrored", testutil.Cols{"source": "direct_human", "user": util.UUIDToString(f.agentID), "priority": 4, "age_minutes": 60})
	person := f.queuePeopleTestTask(t, "people-person", testutil.Cols{"source": "direct_human", "user": f.fx.UserID, "priority": 0, "age_minutes": 0})

	got := f.claimIDs(t, 3)
	if len(got) != 3 || got[0] != person || got[1] != agentWork || got[2] != mirrored {
		t.Fatalf("claim order = %v, want person %s, agent work %s, mirrored %s", got, person, agentWork, mirrored)
	}
}

// Reserved slots stay free for people while other work waits, and the runtime
// cap still bounds everything together.
func TestReservedSlotsAreKeptForPeople(t *testing.T) {
	f := newClaimDecisionFixture(t, 5)
	f.setRuntimeCap(t, int32Ptr(3))
	f.svc.PeopleReservedSlots = 1
	work := testutil.Cols{"source": "delegation", "user": f.fx.UserID, "priority": 4, "age_minutes": 30}
	for _, name := range []string{"reserve-a", "reserve-b", "reserve-c"} {
		f.queuePeopleTestTask(t, name, work)
	}
	if got := f.claimIDs(t, 8); len(got) != 2 {
		t.Fatalf("agent work took %d slots, want 2 of 3", len(got))
	}
	if got := f.claimIDs(t, 8); len(got) != 0 {
		t.Fatalf("agent work took the reserved slot: %v", got)
	}

	first := f.queuePeopleTestTask(t, "reserve-person-1", testutil.Cols{"source": "direct_human", "user": f.fx.UserID, "priority": 0, "age_minutes": 1})
	f.queuePeopleTestTask(t, "reserve-person-2", testutil.Cols{"source": "direct_human", "user": f.fx.UserID, "priority": 0, "age_minutes": 0})
	if got := f.claimIDs(t, 8); len(got) != 1 || got[0] != first {
		t.Fatalf("claimed %v, want only the first person's run %s within the cap", got, first)
	}
}

// Reserving every slot must not stop agent work altogether.
func TestReservedSlotsLeaveOneForOtherWork(t *testing.T) {
	f := newClaimDecisionFixture(t, 5)
	f.setRuntimeCap(t, int32Ptr(1))
	f.svc.PeopleReservedSlots = 5
	f.insertTask(t, "queued")
	if got := f.claimIDs(t, 8); len(got) != 1 {
		t.Fatalf("claimed %d runs, want 1", len(got))
	}
}
