package rooms_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/panyam/mcpkit/experimental/ext/rooms"
)

// listPagesNote is list_pages for resource: its rows, the structured note,
// and the text an agent reads.
func listPagesNote(t *testing.T, a *agent, resource string) ([]rooms.PageInfo, string, string) {
	t.Helper()
	res, err := a.ToolCallFull(t.Context(), "list_pages", map[string]any{"resource": resource})
	require.NoError(t, err)
	require.False(t, res.IsError, text(res))
	var out struct {
		Pages []rooms.PageInfo `json:"pages"`
		Note  string           `json:"note"`
	}
	b, _ := json.Marshal(res.StructuredContent)
	require.NoError(t, json.Unmarshal(b, &out))
	return out.Pages, out.Note, text(res)
}

// agni 2586: a design no tab shows answered [], the same as a wrong name.
func TestListPages_EmptyRoomSaysNoPageJoined(t *testing.T) {
	st := newStack(t)
	a := st.agent(t, "alice", allScopes...)

	pages, note, txt := listPagesNote(t, a, "design:uploads/demo/nobody.kicad_sch")
	assert.Empty(t, pages)
	assert.Equal(t, "no page has joined design:uploads/demo/nobody.kicad_sch", note)
	assert.Contains(t, txt, note)
}

func TestListPages_DeclinedPagesSayHowMany(t *testing.T) {
	st := newStack(t)
	st.page(t, "alice", room, (&recorder{}).tool("show_sheet", "p1", false))
	st.page(t, "alice", room, (&recorder{}).tool("show_sheet", "p2", false))
	a := st.agent(t, "alice", allScopes...)

	var pages []rooms.PageInfo
	var note, txt string
	require.Eventually(t, func() bool {
		pages, note, txt = listPagesNote(t, a, room)
		return len(pages) == 2
	}, 3*time.Second, 10*time.Millisecond)
	assert.Equal(t, "2 pages in "+room+" haven't allowed you", note)
	assert.Contains(t, txt, note)
}

func TestListPages_NoNoteWhenAPageAllowsYou(t *testing.T) {
	st := newStack(t)
	st.page(t, "alice", room, (&recorder{}).tool("show_sheet", "p1", false))
	ok := st.page(t, "alice", room, (&recorder{}).tool("show_sheet", "p2", false))
	ok.SetAgentsAllowed(true)
	a := st.agent(t, "alice", allScopes...)

	require.Eventually(t, func() bool {
		for _, p := range a.pages(t, room) {
			if p.Page == ok.ID() && p.Allowed {
				return true
			}
		}
		return false
	}, 3*time.Second, 10*time.Millisecond)
	_, note, _ := listPagesNote(t, a, room)
	assert.Empty(t, note)
}
