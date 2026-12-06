package main

import (
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"good-winrm/good_vnc"
)

// keyboard sends the local keys to the remote desktop while the window has
// focus.
type keyboard struct {
	// held is what each key sent when pressed, so its release sends the same
	// thing, even if Shift was let go of first
	held map[ebiten.Key]uint32
	keys []ebiten.Key
}

// update sends the keys pressed and released this frame.
func (k *keyboard) update(conn *good_vnc.VncConnection) error {
	if k.held == nil {
		k.held = make(map[ebiten.Key]uint32)
	}
	shift := ebiten.IsKeyPressed(ebiten.KeyShift)

	k.keys = inpututil.AppendJustPressedKeys(k.keys[:0])
	for _, key := range k.keys {
		keysym, ok := toKeysym(key, shift)
		if !ok {
			continue
		}
		k.held[key] = keysym
		if err := conn.SendKey(keysym, true); err != nil {
			return err
		}
	}

	k.keys = inpututil.AppendJustReleasedKeys(k.keys[:0])
	for _, key := range k.keys {
		// Keys held down before the window had focus were never sent
		keysym, ok := k.held[key]
		if !ok {
			continue
		}
		delete(k.held, key)
		if err := conn.SendKey(keysym, false); err != nil {
			return err
		}
	}
	return nil
}

// stop releases every key still held when the window loses focus, since
// their releases will go elsewhere, so none are stuck down remotely.
func (k *keyboard) stop(conn *good_vnc.VncConnection) error {
	for key, keysym := range k.held {
		delete(k.held, key)
		if err := conn.SendKey(keysym, false); err != nil {
			return err
		}
	}
	return nil
}

// toKeysym gives the X11 keysym for key, as typed on a US keyboard. Ebiten's
// keys are positions on a US keyboard whatever the layout.
func toKeysym(key ebiten.Key, shift bool) (uint32, bool) {
	if c, ok := printable[key]; ok {
		if shift {
			return uint32(c[1]), true
		}
		return uint32(c[0]), true
	}
	if key >= ebiten.KeyF1 && key <= ebiten.KeyF24 {
		return 0xffbe + uint32(key-ebiten.KeyF1), true
	}
	keysym, ok := special[key]
	return keysym, ok
}

// printable keys' keysyms are their characters, without and with Shift.
var printable = map[ebiten.Key][2]byte{
	ebiten.KeyA: {'a', 'A'}, ebiten.KeyB: {'b', 'B'}, ebiten.KeyC: {'c', 'C'},
	ebiten.KeyD: {'d', 'D'}, ebiten.KeyE: {'e', 'E'}, ebiten.KeyF: {'f', 'F'},
	ebiten.KeyG: {'g', 'G'}, ebiten.KeyH: {'h', 'H'}, ebiten.KeyI: {'i', 'I'},
	ebiten.KeyJ: {'j', 'J'}, ebiten.KeyK: {'k', 'K'}, ebiten.KeyL: {'l', 'L'},
	ebiten.KeyM: {'m', 'M'}, ebiten.KeyN: {'n', 'N'}, ebiten.KeyO: {'o', 'O'},
	ebiten.KeyP: {'p', 'P'}, ebiten.KeyQ: {'q', 'Q'}, ebiten.KeyR: {'r', 'R'},
	ebiten.KeyS: {'s', 'S'}, ebiten.KeyT: {'t', 'T'}, ebiten.KeyU: {'u', 'U'},
	ebiten.KeyV: {'v', 'V'}, ebiten.KeyW: {'w', 'W'}, ebiten.KeyX: {'x', 'X'},
	ebiten.KeyY: {'y', 'Y'}, ebiten.KeyZ: {'z', 'Z'},

	ebiten.KeyDigit1: {'1', '!'}, ebiten.KeyDigit2: {'2', '@'},
	ebiten.KeyDigit3: {'3', '#'}, ebiten.KeyDigit4: {'4', '$'},
	ebiten.KeyDigit5: {'5', '%'}, ebiten.KeyDigit6: {'6', '^'},
	ebiten.KeyDigit7: {'7', '&'}, ebiten.KeyDigit8: {'8', '*'},
	ebiten.KeyDigit9: {'9', '('}, ebiten.KeyDigit0: {'0', ')'},

	ebiten.KeySpace:        {' ', ' '},
	ebiten.KeyBackquote:    {'`', '~'},
	ebiten.KeyMinus:        {'-', '_'},
	ebiten.KeyEqual:        {'=', '+'},
	ebiten.KeyBracketLeft:  {'[', '{'},
	ebiten.KeyBracketRight: {']', '}'},
	ebiten.KeyBackslash:    {'\\', '|'},
	ebiten.KeySemicolon:    {';', ':'},
	ebiten.KeyQuote:        {'\'', '"'},
	ebiten.KeyComma:        {',', '<'},
	ebiten.KeyPeriod:       {'.', '>'},
	ebiten.KeySlash:        {'/', '?'},
}

// special keys' keysyms, from X11's keysymdef.h.
var special = map[ebiten.Key]uint32{
	ebiten.KeyBackspace:   0xff08,
	ebiten.KeyTab:         0xff09,
	ebiten.KeyEnter:       0xff0d,
	ebiten.KeyPause:       0xff13,
	ebiten.KeyScrollLock:  0xff14,
	ebiten.KeyEscape:      0xff1b,
	ebiten.KeyHome:        0xff50,
	ebiten.KeyArrowLeft:   0xff51,
	ebiten.KeyArrowUp:     0xff52,
	ebiten.KeyArrowRight:  0xff53,
	ebiten.KeyArrowDown:   0xff54,
	ebiten.KeyPageUp:      0xff55,
	ebiten.KeyPageDown:    0xff56,
	ebiten.KeyEnd:         0xff57,
	ebiten.KeyPrintScreen: 0xff61,
	ebiten.KeyInsert:      0xff63,
	ebiten.KeyContextMenu: 0xff67,
	ebiten.KeyNumLock:     0xff7f,
	ebiten.KeyDelete:      0xffff,

	ebiten.KeyNumpadEnter:    0xff8d,
	ebiten.KeyNumpadMultiply: 0xffaa,
	ebiten.KeyNumpadAdd:      0xffab,
	ebiten.KeyNumpadSubtract: 0xffad,
	ebiten.KeyNumpadDecimal:  0xffae,
	ebiten.KeyNumpadDivide:   0xffaf,
	ebiten.KeyNumpad0:        0xffb0,
	ebiten.KeyNumpad1:        0xffb1,
	ebiten.KeyNumpad2:        0xffb2,
	ebiten.KeyNumpad3:        0xffb3,
	ebiten.KeyNumpad4:        0xffb4,
	ebiten.KeyNumpad5:        0xffb5,
	ebiten.KeyNumpad6:        0xffb6,
	ebiten.KeyNumpad7:        0xffb7,
	ebiten.KeyNumpad8:        0xffb8,
	ebiten.KeyNumpad9:        0xffb9,
	ebiten.KeyNumpadEqual:    0xffbd,

	ebiten.KeyShiftLeft:    0xffe1,
	ebiten.KeyShiftRight:   0xffe2,
	ebiten.KeyControlLeft:  0xffe3,
	ebiten.KeyControlRight: 0xffe4,
	ebiten.KeyCapsLock:     0xffe5,
	ebiten.KeyAltLeft:      0xffe9,
	ebiten.KeyAltRight:     0xffea,
	// Cmd on a Mac, the Windows key elsewhere
	ebiten.KeyMetaLeft:  0xffeb,
	ebiten.KeyMetaRight: 0xffec,
}
