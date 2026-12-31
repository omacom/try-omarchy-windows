#!/usr/bin/env python3
"""Compile real SDL grab and mouse-mode paths against mocked SDL2 grab APIs."""
import argparse
from pathlib import Path
import subprocess
import tempfile

parser = argparse.ArgumentParser()
parser.add_argument('source', type=Path, help='patched QEMU source directory')
source = (parser.parse_args().source / 'ui/sdl2.c').read_text()

begin = source.index('static void sdl_set_window_grab(')
grab_code = source[begin:source.index('static void sdl_mouse_mode_change(', begin)]

harness = r'''
#include <assert.h>
#include <stdbool.h>
#include <stdio.h>
#include <string.h>

#define SDL_TRUE 1
#define SDL_FALSE 0
#define SDL_WINDOW_INPUT_FOCUS 1
#define SDL_HINT_GRAB_KEYBOARD "SDL_GRAB_KEYBOARD"
typedef int SDL_bool;

typedef struct { bool graphic, absolute; } QemuConsole;
typedef struct { QemuConsole *con; } DisplayChangeListener;
typedef struct {
    int w, h, flags;
    SDL_bool mouse_grab, keyboard_grab;
    int keyboard_grab_calls;
} SDL_Window;

struct sdl2_console {
    DisplayChangeListener dcl;
    SDL_Window *real_window;
    bool guest_cursor;
    void *guest_sprite;
    int guest_x, guest_y;
};

static struct sdl2_console consoles[3], *sdl2_console = consoles;
static int sdl2_num_outputs = 3;
static int gui_grab, absolute_enabled, gui_fullscreen;
static SDL_bool grab_keyboard_hint = SDL_FALSE;
static int mock_mouse_x = 100, mock_mouse_y = 100;
static int relative_mode = -1, captions = 0, warps = 0;

static bool qemu_console_is_graphic(QemuConsole *c) { return c->graphic; }
static bool qemu_input_is_absolute(QemuConsole *c) { return c->absolute; }
static int SDL_GetWindowFlags(SDL_Window *w) { return w->flags; }
static void SDL_GetWindowSize(SDL_Window *w, int *x, int *y) { *x = w->w; *y = w->h; }
static void SDL_GetMouseState(int *x, int *y) { *x = mock_mouse_x; *y = mock_mouse_y; }
static void SDL_SetRelativeMouseMode(SDL_bool mode) { relative_mode = mode; }
static void SDL_WarpMouseInWindow(SDL_Window *w, int x, int y) { (void)w; (void)x; (void)y; warps++; }
static void sdl_show_cursor(struct sdl2_console *s) { (void)s; }
static void sdl_update_caption(struct sdl2_console *s) { (void)s; captions++; }

static SDL_bool SDL_GetHintBoolean(const char *name, SDL_bool fallback) {
    assert(!strcmp(name, SDL_HINT_GRAB_KEYBOARD));
    return grab_keyboard_hint ? SDL_TRUE : fallback;
}

static void SDL_SetWindowMouseGrab(SDL_Window *w, SDL_bool grabbed) {
    assert(w != NULL);
    w->mouse_grab = grabbed;
}

static void SDL_SetWindowKeyboardGrab(SDL_Window *w, SDL_bool grabbed) {
    assert(w != NULL);
    w->keyboard_grab = grabbed;
    w->keyboard_grab_calls++;
}
''' + grab_code + r'''
int main(void) {
    SDL_Window windows[2] = {
        { .w = 800, .h = 600, .flags = SDL_WINDOW_INPUT_FOCUS },
        { .w = 800, .h = 600, .flags = 0 },
    };
    QemuConsole qcon[3] = {
        { .graphic = true, .absolute = true },
        { .graphic = true, .absolute = true },
        { .graphic = true, .absolute = true },
    };
    consoles[0].dcl.con = &qcon[0]; consoles[0].real_window = &windows[0];
    consoles[1].dcl.con = &qcon[1]; consoles[1].real_window = &windows[1];
    consoles[2].dcl.con = &qcon[2]; consoles[2].real_window = NULL;

    /* Absolute pointer with external keyboard hook: gui_grab and caption update, no mouse or keyboard grab. */
    grab_keyboard_hint = SDL_FALSE;
    sdl_grab_start(&consoles[0]);
    assert(gui_grab == 1 && captions == 1);
    assert(windows[0].mouse_grab == SDL_FALSE);
    assert(windows[0].keyboard_grab == SDL_FALSE);

    /* With SDL keyboard grab enabled (raw QEMU), keyboard is still grabbed without grabbing mouse. */
    grab_keyboard_hint = SDL_TRUE;
    sdl_grab_start(&consoles[0]);
    assert(windows[0].mouse_grab == SDL_FALSE);
    assert(windows[0].keyboard_grab == SDL_TRUE);

    /* sdl_grab_end releases keyboard grab even if the hint was flipped off afterwards. */
    grab_keyboard_hint = SDL_FALSE;
    sdl_grab_end(&consoles[0]);
    assert(gui_grab == 0);
    assert(windows[0].mouse_grab == SDL_FALSE);
    assert(windows[0].keyboard_grab == SDL_FALSE);

    /* Relative pointer (boot before virtio-tablet attaches, or PS/2-only guest): mouse grab is active. */
    qcon[0].absolute = false;
    qcon[1].absolute = false;
    gui_fullscreen = 1;
    sdl_grab_start(&consoles[0]);
    assert(gui_grab == 1 && windows[0].mouse_grab == SDL_TRUE);

    /* Guest brings virtio-tablet online while fullscreen and pointer is outside the window. */
    windows[1].mouse_grab = SDL_TRUE;
    int unfocused_kbd_calls = windows[1].keyboard_grab_calls;
    grab_keyboard_hint = SDL_TRUE;
    qcon[0].absolute = true;
    qcon[1].absolute = true;
    mock_mouse_x = 0; mock_mouse_y = 0;
    pending_mouse_mode_change = true;
    sdl_apply_pending_mouse_mode(&consoles[0]);
    assert(absolute_enabled == 1 && relative_mode == SDL_FALSE && gui_grab == 1);
    assert(windows[0].mouse_grab == SDL_FALSE && windows[1].mouse_grab == SDL_FALSE);
    assert(windows[1].keyboard_grab_calls == unfocused_kbd_calls);

    /* Dropping back to relative mode in fullscreen re-grabs only the focused window. */
    grab_keyboard_hint = SDL_FALSE;
    qcon[0].absolute = false;
    qcon[1].absolute = false;
    pending_mouse_mode_change = true;
    sdl_apply_pending_mouse_mode(&consoles[0]);
    assert(absolute_enabled == 0 && gui_grab == 1);
    assert(windows[0].mouse_grab == SDL_TRUE && windows[1].mouse_grab == SDL_FALSE);

    /* Dropping back to relative mode in windowed mode ends the grab cleanly. */
    qcon[0].absolute = true;
    pending_mouse_mode_change = true;
    sdl_apply_pending_mouse_mode(&consoles[0]);
    assert(absolute_enabled == 1 && windows[0].mouse_grab == SDL_FALSE);
    gui_fullscreen = 0;
    qcon[0].absolute = false;
    pending_mouse_mode_change = true;
    sdl_apply_pending_mouse_mode(&consoles[0]);
    assert(absolute_enabled == 0 && gui_grab == 0 && windows[0].mouse_grab == SDL_FALSE);

    return 0;
}
'''

with tempfile.TemporaryDirectory(prefix='tryomarchy-sdl-mouse-grab-') as temporary:
    root = Path(temporary)
    (root / 'test.c').write_text(harness)
    subprocess.run(
        ['gcc', '-std=gnu11', '-O2', '-Wall', '-Werror', str(root / 'test.c'), '-o', str(root / 'test')],
        check=True,
    )
    subprocess.run([str(root / 'test')], check=True)
print('ok - absolute pointers skip SDL mouse grab, release boot grabs on tablet attach and keep relative grabs')
