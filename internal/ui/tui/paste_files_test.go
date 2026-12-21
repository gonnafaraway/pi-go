package tui

import (
	"slices"
	"testing"

	"github.com/dop251/goja"
)

func TestFinderFileSelection(t *testing.T) {
	// Only simulated pasteboard items are read, in Finder order.
	vm := goja.New()
	data, err := vm.RunString(`
  var ObjC={import:function(){},unwrap:function(x){return x}}
  var values=['file:///tmp/%D1%8F%20x.txt',null,'file://localhost/dir/a%23b']
  var $={NSPasteboard:{generalPasteboard:{pasteboardItems:{
   count:values.length,
   objectAtIndex:function(i){return {stringForType:function(kind){
    if (kind!=='public.file-url') throw Error(kind)
    return values[i]
   }}}
  }}}}
 ` + finderScript + "\nrun()")
	if err != nil {
		t.Fatal(err)
	}
	files, err := fileURLs([]byte(data.String()))
	if err != nil || !slices.Equal(files, []string{"/tmp/я x.txt", "/dir/a#b"}) {
		t.Fatal(files, err)
	}
	s := queuedScreen(t)
	s.editor.SetValue("слово\nдве")
	s.editor.SetCursorColumn(1)
	s.acceptPaste(pasteResult{id: s.pasteID, files: files})
	if got := s.editor.Value(); got != "слово\nд /tmp/я x.txt\n/dir/a#b ве" {
		t.Fatal(got)
	}
	if len(s.edits.undo) != 1 || s.edits.undo[0].text != "слово\nдве" {
		t.Fatal(s.edits.undo)
	}
}

func TestShellFileSelection(t *testing.T) {
	paths := []string{"/one/x-1~:@", "/two/a b", "/x/a'b", "/三/$HOME"}
	got := pathsAtCursor(editSnapshot{text: "!cat ", col: 5}, paths)
	want := `/one/x-1~:@ '/two/a b' '/x/a'\''b' '/三/$HOME'`
	if got != want || paths[2] != "/x/a'b" {
		t.Fatal(got, paths)
	}
	if got := pathsAtCursor(editSnapshot{text: "", col: 0}, paths[:1]); got != paths[0] {
		t.Fatal(got)
	}
}

func TestClipboardRejectsWholeUnsafeSelection(t *testing.T) {
	for _, input := range []string{
		"file:///a%0Ab", "file:///ab%00", "file:///a%1Bb", "file:///a%C2%85", "file:///a%FF", "https://example.org/a", "file://remote/a", "file:relative",
	} {
		got, err := fileURLs([]byte(`["file:///ok","` + input + `"]`))
		if err == nil || got != nil {
			t.Fatal(input, got, err)
		}
	}
}
