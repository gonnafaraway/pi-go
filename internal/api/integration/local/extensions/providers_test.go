package extensions

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/integration/external/modelstore"
)

func TestCatalogRestoredAfterRestart(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "extension.ts")
	const source = `export default pi=>{
	  let models=[];
	  pi.registerProvider("demo",{
	    baseUrl:"https://fixture.invalid",api:"openai-completions",
	    getModels:()=>models,
	    async refreshModels(ctx) {
	      if (!ctx.allowNetwork) {
	        models=ctx.stored?.models ?? [];
	        return;
	      }
	      const next=[{id:"online",vendorField:"value"}];
	      const ok=await ctx.publish({
	        persist: {models:next,source:"test-fixture",etag:'"opaque"',checkedAt:100},
	        update() {models=next}
	      });
	      if (!ok) throw Error("publication rejected");
	      if (ctx.stored!==undefined) throw Error("snapshot mutated");
	    }
	  })
	}`
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	check := func(online bool, want string) {
		t.Helper()
		loader := make(Loader)
		items, err := loader.Providers(t.Context(), []string{path}, online, modelstore.Open(dir))
		if err != nil || len(items) != 1 || len(items[0].Models) != 1 || items[0].Models[0].ID != want {
			t.Fatal(items, err)
		}
	}
	check(true, "online")
	check(false, "online")
	if root := os.Getenv("PI_TEST_PI_NPM"); root != "" {
		script := filepath.Join("..", "..", "..", "..", "..", "benchmarks", "model-store.mjs")
		cmd := exec.CommandContext(t.Context(), "node", script, root, filepath.Join(dir, "models-store.json"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Pi model fixture: %v %s", err, output)
		}
		check(false, "from-pi")
	}
}
