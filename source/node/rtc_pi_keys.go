package main

// rtcLinuxKeys: a viewer names keys by their place on the keyboard (the browser's
// KeyboardEvent.code); these are the Linux codes for the same places, so the Pi's own
// keyboard layout decides what they type.
var rtcLinuxKeys = func() map[string]int {
	m := map[string]int{
		"Escape": 1, "Minus": 12, "Equal": 13, "Backspace": 14, "Tab": 15,
		"BracketLeft": 26, "BracketRight": 27, "Enter": 28, "ControlLeft": 29, "Semicolon": 39, "Quote": 40,
		"Backquote": 41, "ShiftLeft": 42, "Backslash": 43, "Comma": 51, "Period": 52, "Slash": 53, "ShiftRight": 54,
		"NumpadMultiply": 55, "AltLeft": 56, "Space": 57, "CapsLock": 58, "NumLock": 69, "ScrollLock": 70,
		"Numpad7": 71, "Numpad8": 72, "Numpad9": 73, "NumpadSubtract": 74, "Numpad4": 75, "Numpad5": 76,
		"Numpad6": 77, "NumpadAdd": 78, "Numpad1": 79, "Numpad2": 80, "Numpad3": 81, "Numpad0": 82,
		"NumpadDecimal": 83, "IntlBackslash": 86, "F11": 87, "F12": 88, "NumpadEnter": 96, "ControlRight": 97,
		"NumpadDivide": 98, "PrintScreen": 99, "AltRight": 100, "Home": 102, "ArrowUp": 103, "PageUp": 104,
		"ArrowLeft": 105, "ArrowRight": 106, "End": 107, "ArrowDown": 108, "PageDown": 109, "Insert": 110,
		"Delete": 111, "Pause": 119, "MetaLeft": 125, "MetaRight": 126, "ContextMenu": 127,
	}
	row := func(first int, names ...string) {
		for i, n := range names {
			m[n] = first + i
		}
	}
	row(2, "Digit1", "Digit2", "Digit3", "Digit4", "Digit5", "Digit6", "Digit7", "Digit8", "Digit9", "Digit0")
	row(16, "KeyQ", "KeyW", "KeyE", "KeyR", "KeyT", "KeyY", "KeyU", "KeyI", "KeyO", "KeyP")
	row(30, "KeyA", "KeyS", "KeyD", "KeyF", "KeyG", "KeyH", "KeyJ", "KeyK", "KeyL")
	row(44, "KeyZ", "KeyX", "KeyC", "KeyV", "KeyB", "KeyN", "KeyM")
	row(59, "F1", "F2", "F3", "F4", "F5", "F6", "F7", "F8", "F9", "F10")
	return m
}()
