#!/usr/bin/env python3
"""Exercise actual SDL teardown helpers with a delayed scanout-disable event."""
import argparse
from pathlib import Path
import subprocess
import tempfile

parser = argparse.ArgumentParser()
parser.add_argument('source', type=Path)
source = parser.parse_args().source.read_text(encoding='utf-8')
def section(start, end):
    return source[source.index(start):source.index(end)]


frame = section('static void sdl2_set_scanout_mode(', 'static void sdl2_gl_render_surface(')
switch = section('void sdl2_gl_switch(', 'QEMUGLContext sdl2_gl_create_context(')
flush = section('void sdl2_gl_scanout_flush(', '#ifdef CONFIG_GBM')
harness = r'''
#include <assert.h>
#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>
#define container_of(ptr, type, member) ((type *)((char *)(ptr) - offsetof(type, member)))
typedef struct { bool placeholder; int width, height; } DisplaySurface;
typedef struct { int con, update_interval; } DisplayChangeListener;
typedef struct { int framebuffer, width, height, picture; } egl_fb;
typedef struct { unsigned width, height; } QemuUIInfo;
static QemuUIInfo target = {1920, 1080};
static int64_t now;
static int presents, frame_drawn;
static bool framebuffer_complete = true;
#define GL_FRAMEBUFFER 0
#define GL_FRAMEBUFFER_COMPLETE 1
#define QEMU_CLOCK_REALTIME 0
#define SDL2_REFRESH_INTERVAL_BUSY 10
struct sdl2_console {
    bool scanout_mode, opengl;
    int real_window, winctx, w, h, updates, idle_counter;
    int64_t hold_frame_until;
    bool y0_top;
    egl_fb guest_fb, held_frame, win_fb;
    void *gls;
    DisplaySurface *surface;
    DisplayChangeListener dcl;
};
static void egl_fb_destroy(egl_fb *fb) { *fb = (egl_fb){0}; }
static int glCheckFramebufferStatus(int kind) { return framebuffer_complete; }
static int64_t qemu_clock_get_ms(int clock) { return now; }
static const QemuUIInfo *dpy_get_ui_info(int con) { return &target; }
static void egl_fb_setup_new_tex(egl_fb *fb, int w, int h)
{
    *fb = (egl_fb){1, w, h, 0};
}
static void egl_fb_setup_default(egl_fb *fb, int w, int h, int x, int y)
{
    *fb = (egl_fb){0, w, h, 0};
}
static void egl_fb_blit(egl_fb *dst, egl_fb *src, bool flip)
{
    assert(src->framebuffer);
    if (dst->framebuffer) {
        dst->picture = src->picture;
    } else {
        frame_drawn = src->picture;
    }
}
static void SDL_GL_SetSwapInterval(int interval) {}
static void SDL_GL_SwapWindow(int window) { assert(window); presents++; }
static void SDL_GetWindowSize(int window, int *w, int *h) { *w = 1920; *h = 1080; }
static void sdl2_window_presented(struct sdl2_console *s, int w, int h) {}
static void surface_gl_destroy_texture(void *gls, DisplaySurface *surface) {}
static void surface_gl_create_texture(void *gls, DisplaySurface *surface) { assert(gls); }
static int SDL_GL_MakeCurrent(int window, int context) { return 0; }
static bool surface_is_placeholder(DisplaySurface *surface) { return surface->placeholder; }
static int qemu_console_get_index(int con) { return con; }
static void qemu_gl_fini_shader(void *gls) {}
static void *qemu_gl_init_shader(void) { return (void *)1; }
static void sdl2_window_destroy(struct sdl2_console *s) { s->real_window = s->winctx = 0; }
static void sdl2_window_create(struct sdl2_console *s) { s->real_window = s->winctx = 1; }
static void sdl2_window_resize(struct sdl2_console *s) {}
static int surface_width(DisplaySurface *s) { return s->width; }
static int surface_height(DisplaySurface *s) { return s->height; }
static void sdl2_gl_render_surface(struct sdl2_console *s) { frame_drawn = -1; presents++; }
static void graphic_hw_update(int con) {}
static void sdl2_poll_events(struct sdl2_console *s) {}
void sdl2_gl_redraw(struct sdl2_console *s);
''' + frame + switch + flush + r'''
int main(void) {
    DisplaySurface active = {false, 1280, 720}, disabled = {true, 640, 480};
    struct sdl2_console s = {.opengl = true, .real_window = 1, .winctx = 1,
        .gls = (void *)1, .surface = &active, .dcl = {.con = 1}};
    for (int repeat = 0; repeat < 3; repeat++) {
        s.scanout_mode = true;
        s.guest_fb.framebuffer = 7;
        sdl2_gl_switch(&s.dcl, &disabled);
        /* A delayed disable must not recreate a texture with a dead shader. */
        sdl2_set_scanout_mode(&s, false);
        assert(!s.guest_fb.framebuffer && !s.scanout_mode && !s.gls && !s.real_window);
        sdl2_gl_switch(&s.dcl, &active);
        assert(s.gls && s.real_window && s.surface == &active);
    }
    s.scanout_mode = true;
    s.guest_fb = (egl_fb){7, 1280, 720, 42};
    s.w = 1280;
    s.h = 720;
    framebuffer_complete = false;
    sdl2_gl_hold_frame(&s);
    assert(!s.held_frame.framebuffer);
    framebuffer_complete = true;
    sdl2_gl_hold_frame(&s);
    sdl2_gl_redraw(&s);
    assert(presents == 1 && frame_drawn == 42);

    /* The guest can flush the old dimensions or disconnect the scanout
     * while switching. Neither may replace the old picture. */
    s.guest_fb.picture = 13;
    sdl2_gl_scanout_flush(&s.dcl, 0, 0, 1280, 720);
    assert(presents == 1 && frame_drawn == 42);
    sdl2_gl_switch(&s.dcl, &disabled);
    sdl2_set_scanout_mode(&s, false);
    s.updates = 1;
    sdl2_gl_refresh(&s.dcl);
    sdl2_gl_redraw(&s);
    assert(s.real_window && presents == 2 && frame_drawn == 42);

    /* A new resource can be allocated before it is rendered. Only its
     * matching flush replaces the old frame. */
    sdl2_gl_switch(&s.dcl, &active);
    s.scanout_mode = true;
    s.guest_fb = (egl_fb){8, 1920, 1080, 99};
    s.w = 1920;
    s.h = 1080;
    sdl2_gl_redraw(&s);
    assert(presents == 3 && frame_drawn == 42);
    sdl2_gl_scanout_flush(&s.dcl, 0, 0, 1920, 1080);
    assert(presents == 4 && frame_drawn == 99 && !s.held_frame.framebuffer);
    sdl2_gl_refresh(&s.dcl);
    assert(presents == 4 && frame_drawn == 99 &&
           "a software refresh must not cover the new GL scanout");

    /* A genuinely unplugged secondary still closes at the deadline. */
    sdl2_gl_hold_frame(&s);
    sdl2_gl_switch(&s.dcl, &disabled);
    sdl2_set_scanout_mode(&s, false);
    now = 3000;
    sdl2_gl_refresh(&s.dcl);
    assert(!s.real_window && !s.held_frame.framebuffer);
    return 0;
}
'''
with tempfile.TemporaryDirectory(prefix='tryomarchy-scanout-') as temporary:
    root = Path(temporary)
    (root / 'test.c').write_text(harness, encoding='utf-8')
    subprocess.run(['gcc', '-std=gnu11', '-O2', str(root / 'test.c'),
                    '-o', str(root / 'test.exe')], check=True)
    subprocess.run([str(root / 'test.exe')], check=True)
print('ok - secondary SDL scanout teardown and full screen frame handoff')
