//go:build darwin

package securecopy

import (
	"errors"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// appkit is loaded before any class is looked up: package variables are
// initialized before init() runs, and in dependency order, so each class
// goes through class() to depend on it.
var appkit = dlopen("/System/Library/Frameworks/AppKit.framework/AppKit")

func class(name string) objc.Class {
	_ = appkit
	return objc.GetClass(name)
}

func dlopen(path string) uintptr {
	h, err := purego.Dlopen(path, purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		panic(err)
	}
	return h
}

var (
	class_NSPasteboard      = class("NSPasteboard")
	class_NSPasteboardItem  = class("NSPasteboardItem")
	class_NSData            = class("NSData")
	class_NSString          = class("NSString")
	class_NSArray           = class("NSArray")
	class_NSAutoreleasePool = class("NSAutoreleasePool")

	sel_alloc                = objc.RegisterName("alloc")
	sel_init                 = objc.RegisterName("init")
	sel_release              = objc.RegisterName("release")
	sel_drain                = objc.RegisterName("drain")
	sel_generalPasteboard    = objc.RegisterName("generalPasteboard")
	sel_changeCount          = objc.RegisterName("changeCount")
	sel_clearContents        = objc.RegisterName("clearContents")
	sel_pasteboardItems      = objc.RegisterName("pasteboardItems")
	sel_writeObjects         = objc.RegisterName("writeObjects:")
	sel_types                = objc.RegisterName("types")
	sel_count                = objc.RegisterName("count")
	sel_objectAtIndex        = objc.RegisterName("objectAtIndex:")
	sel_dataForType          = objc.RegisterName("dataForType:")
	sel_setDataForType       = objc.RegisterName("setData:forType:")
	sel_data                 = objc.RegisterName("data")
	sel_stringWithUTF8String = objc.RegisterName("stringWithUTF8String:")
	sel_arrayWithObjects     = objc.RegisterName("arrayWithObjects:count:")
	sel_dataWithBytesLength  = objc.RegisterName("dataWithBytes:length:")
)

var (
	cgEventCreateKeyboardEvent func(source uintptr, key uint16, down bool) uintptr
	cgEventSetFlags            func(ev uintptr, flags uint64)
	cgEventPost                func(tap uint32, ev uintptr)
	cfRelease                  func(ref uintptr)
	axIsProcessTrusted         func() bool
)

func init() {
	cg := dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics")
	purego.RegisterLibFunc(&cgEventCreateKeyboardEvent, cg, "CGEventCreateKeyboardEvent")
	purego.RegisterLibFunc(&cgEventSetFlags, cg, "CGEventSetFlags")
	purego.RegisterLibFunc(&cgEventPost, cg, "CGEventPost")
	purego.RegisterLibFunc(&cfRelease, dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation"), "CFRelease")
	purego.RegisterLibFunc(&axIsProcessTrusted, dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices"), "AXIsProcessTrusted")
}

const (
	kVKANSIC                   = 8        // the C key (US/ANSI position)
	kCGEventFlagMaskCmd        = 0x100000 // ⌘
	kCGHIDEventTap      uint32 = 0
)

func trusted() bool { return axIsProcessTrusted() }

func pool() (drain func()) {
	runtime.LockOSThread()
	p := objc.ID(class_NSAutoreleasePool).Send(sel_alloc).Send(sel_init)
	return func() {
		p.Send(sel_drain)
		runtime.UnlockOSThread()
	}
}

func pasteboard() objc.ID { return objc.ID(class_NSPasteboard).Send(sel_generalPasteboard) }

func changeCount() int {
	defer pool()()
	return int(pasteboard().Send(sel_changeCount))
}

func clearPasteboard() {
	defer pool()()
	pasteboard().Send(sel_clearContents)
}

// sendCopy presses ⌘C, with only ⌘ held whatever keys the hotkey left down.
func sendCopy() error {
	for _, down := range []bool{true, false} {
		ev := cgEventCreateKeyboardEvent(0, kVKANSIC, down)
		if ev == 0 {
			return errors.New("could not create the ⌘C key event")
		}
		cgEventSetFlags(ev, kCGEventFlagMaskCmd)
		cgEventPost(kCGHIDEventTap, ev)
		cfRelease(ev)
	}
	return nil
}

func nsString(s string) objc.ID {
	b := append([]byte(s), 0)
	str := objc.ID(class_NSString).Send(sel_stringWithUTF8String, unsafe.SliceData(b))
	runtime.KeepAlive(b)
	return str
}

// conceal rewrites the clipboard with the same items, every type of each,
// plus the concealed marker on the first; it returns the new change count.
func conceal() (int, error) {
	defer pool()()
	pb := pasteboard()
	items := pb.Send(sel_pasteboardItems)
	n := 0
	if items != 0 {
		n = int(items.Send(sel_count))
	}
	if n == 0 {
		return 0, errors.New("the clipboard is empty")
	}
	copies := make([]objc.ID, 0, n)
	defer func() {
		for _, c := range copies {
			c.Send(sel_release)
		}
	}()
	for i := 0; i < n; i++ {
		src := items.Send(sel_objectAtIndex, uintptr(i))
		dst := objc.ID(class_NSPasteboardItem).Send(sel_alloc).Send(sel_init)
		copies = append(copies, dst)
		types := src.Send(sel_types)
		for j := 0; types != 0 && j < int(types.Send(sel_count)); j++ {
			t := types.Send(sel_objectAtIndex, uintptr(j))
			if data := src.Send(sel_dataForType, t); data != 0 {
				dst.Send(sel_setDataForType, data, t)
			}
		}
		if i == 0 {
			dst.Send(sel_setDataForType, objc.ID(class_NSData).Send(sel_data), nsString(ConcealedType))
		}
	}
	arr := objc.ID(class_NSArray).Send(sel_arrayWithObjects, unsafe.SliceData(copies), len(copies))
	runtime.KeepAlive(copies)
	pb.Send(sel_clearContents)
	if !objc.Send[bool](pb, sel_writeObjects, arr) {
		return 0, errors.New("the clipboard refused the write")
	}
	return int(pb.Send(sel_changeCount)), nil
}

// writeConcealed puts text on the clipboard with the concealed marker, in
// one write; it returns the new change count.
func writeConcealed(text []byte) (int, error) {
	defer pool()()
	item := objc.ID(class_NSPasteboardItem).Send(sel_alloc).Send(sel_init)
	defer item.Send(sel_release)
	data := objc.ID(class_NSData).Send(sel_dataWithBytesLength, unsafe.SliceData(text), len(text))
	runtime.KeepAlive(text)
	item.Send(sel_setDataForType, data, nsString("public.utf8-plain-text"))
	item.Send(sel_setDataForType, objc.ID(class_NSData).Send(sel_data), nsString(ConcealedType))
	objs := []objc.ID{item}
	arr := objc.ID(class_NSArray).Send(sel_arrayWithObjects, unsafe.SliceData(objs), len(objs))
	runtime.KeepAlive(objs)
	pb := pasteboard()
	pb.Send(sel_clearContents)
	if !objc.Send[bool](pb, sel_writeObjects, arr) {
		return 0, errors.New("the clipboard refused the write")
	}
	return int(pb.Send(sel_changeCount)), nil
}
