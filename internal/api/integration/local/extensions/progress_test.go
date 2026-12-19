package extensions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
)

func TestExtensionProgress(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.ts")
	source := `export default pi=>{
  pi.on("tool_execution_update",(event,ctx)=>ctx.ui.notify(event.partialResult.content[0].text))
  pi.registerTool({name:"index",parameters:{type:"object"},execute(id,params,signal,onUpdate){
   const partial={content:[{type:"text",text:"first"}],details:{count:1}}
   onUpdate(partial)
   partial.content[0].text="second"
   partial.details.count++
   onUpdate(partial)
   return {content:[{type:"text",text:"done"}]}
  }})
 }`
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	base, err := tools.New("read", "")
	if err != nil {
		t.Fatal(err)
	}
	hooks, err := New(t.Context(), base, []string{path}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	var notes []string
	ctx := agent.WithProgress(t.Context(), func(update agent.ToolUpdate) {
		if update.Details["count"] != float64(len(notes)+1) {
			t.Error(update)
		}
		event := agent.Event{Type: "tool_execution_update", PartialResult: &update}
		notes = append(notes, hooks.Observe(t.Context(), event)...)
	})
	result, err := hooks.ExecuteCall(ctx, agent.Block{ID: "a", Name: "index", Arguments: json.RawMessage("{}")})
	if err != nil || len(result) != 1 || result[0].Text != "done" || len(notes) != 2 || notes[0] != "first" ||
		notes[1] != "second" {
		t.Fatal(result, notes, err)
	}
}
