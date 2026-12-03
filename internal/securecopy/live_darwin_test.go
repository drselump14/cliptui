//go:build darwin

package securecopy

import (
	"bytes"
	"os"
	"runtime"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego/objc"
)

// TestConcealLive rewrites the real clipboard, so it only runs when asked:
// CLIPTUI_LIVE_PASTEBOARD=1 go test ./internal/securecopy -run Live
// It leaves the clipboard empty.
func TestConcealLive(t *testing.T) {
	if os.Getenv("CLIPTUI_LIVE_PASTEBOARD") != "1" {
		t.Skip("set CLIPTUI_LIVE_PASTEBOARD=1 to run (overwrites the clipboard)")
	}
	const text = "cliptui secure-copy self-test"
	const plain = "public.utf8-plain-text"
	// Start from a marked copy (Transient), so a running daemon skips it.
	func() {
		defer pool()()
		item := objc.ID(class_NSPasteboardItem).Send(sel_alloc).Send(sel_init)
		defer item.Send(sel_release)
		b := []byte(text)
		data := objc.ID(class_NSData).Send(objc.RegisterName("dataWithBytes:length:"), unsafe.SliceData(b), len(b))
		runtime.KeepAlive(b)
		item.Send(sel_setDataForType, data, nsString(plain))
		item.Send(sel_setDataForType, objc.ID(class_NSData).Send(sel_data), nsString("org.nspasteboard.TransientType"))
		objs := []objc.ID{item}
		arr := objc.ID(class_NSArray).Send(sel_arrayWithObjects, unsafe.SliceData(objs), len(objs))
		runtime.KeepAlive(objs)
		pasteboard().Send(sel_clearContents)
		if !objc.Send[bool](pasteboard(), sel_writeObjects, arr) {
			t.Fatalf("setup write failed (array count %d)", int(arr.Send(sel_count)))
		}
	}()

	n, err := conceal()
	if err != nil {
		t.Fatal(err)
	}
	if n != changeCount() {
		t.Errorf("change count %d, clipboard at %d", n, changeCount())
	}
	got := map[string][]byte{}
	func() {
		defer pool()()
		items := pasteboard().Send(sel_pasteboardItems)
		if int(items.Send(sel_count)) != 1 {
			t.Fatalf("want 1 item, got %d", int(items.Send(sel_count)))
		}
		item := items.Send(sel_objectAtIndex, 0)
		types := item.Send(sel_types)
		for j := 0; j < int(types.Send(sel_count)); j++ {
			ty := types.Send(sel_objectAtIndex, uintptr(j))
			name := goString(ty)
			got[name] = bytesOf(item.Send(sel_dataForType, ty))
		}
	}()
	if !bytes.Equal(got[plain], []byte(text)) {
		t.Errorf("text not kept: types %v", keys(got))
	}
	for _, want := range []string{ConcealedType, "org.nspasteboard.TransientType"} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing %s: types %v", want, keys(got))
		}
	}
	if !ClearIf(n) {
		t.Error("ClearIf didn't clear")
	}
	if ClearIf(n) {
		t.Error("ClearIf cleared again after a change")
	}
}

func goString(s objc.ID) string {
	const utf8 = 4 // NSUTF8StringEncoding
	return string(bytesOf(s.Send(objc.RegisterName("dataUsingEncoding:"), utf8)))
}

func bytesOf(d objc.ID) []byte {
	if d == 0 {
		return nil
	}
	n := int(d.Send(objc.RegisterName("length")))
	out := make([]byte, n)
	if n > 0 {
		d.Send(objc.RegisterName("getBytes:length:"), unsafe.SliceData(out), n)
	}
	return out
}

func keys(m map[string][]byte) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
