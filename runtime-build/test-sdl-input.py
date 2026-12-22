#!/usr/bin/env python3
"""Exercise real SDL window lookup and pointer handlers during output changes."""
import argparse
from pathlib import Path
import subprocess
import tempfile

parser = argparse.ArgumentParser()
parser.add_argument('source', type=Path)
source = parser.parse_args().source.read_text(encoding='utf-8')
lookup = source[source.index('static struct sdl2_console *get_scon_from_window('):
                source.index('void sdl2_window_create(')]
handlers = source[source.index('static int sdl2_guest_position('):
                  source.index('static void sdl_send_wheel_buttons(')]
harness = r'''
#include <assert.h>
#include <stdbool.h>
#include <stdint.h>
#include <stddef.h>
#define MIN(a,b) ((a)<(b)?(a):(b))
#define MAX(a,b) ((a)>(b)?(a):(b))
typedef struct {int w, h;} SDL_Window;
typedef struct {int x, y, w, h;} SDL_Rect;
typedef struct {int w, h;} Surface;
typedef struct {uint32_t windowID; int x, y, button;} SDL_MouseButtonEvent;
typedef struct {int type; struct {uint32_t windowID; int x,y,xrel,yrel,state;} motion;
    SDL_MouseButtonEvent button;} SDL_Event;
struct sdl2_console {SDL_Window *real_window; Surface *surface; struct {int con;} dcl;};
static SDL_Window window = {320,200};
static Surface surface = {640,400};
static struct sdl2_console sdl2_console[2];
static int sdl2_num_outputs = 2, gui_grab, gui_fullscreen, absolute_enabled;
static int sent, last_x, last_y;
enum {SDL_MOUSEBUTTONUP=1,SDL_MOUSEBUTTONDOWN,SDL_BUTTON_LEFT=1};
#define SDL_BUTTON(b) (1 << ((b)-1))
static SDL_Window *SDL_GetWindowFromID(uint32_t id) {return id==11?&window:NULL;}
static void SDL_GetWindowSize(SDL_Window *w,int *x,int *y) {*x=w?w->w:0;*y=w?w->h:0;}
/* The part of the window the guest is shown in: all of it, or the one set here. */
static SDL_Rect shown;
static void sdl2_drawn_area(struct sdl2_console *s,int w,int h,SDL_Rect *area) {
    assert(w==s->surface->w && h==s->surface->h);
    *area=shown.w?shown:(SDL_Rect){0,0,s->real_window->w,s->real_window->h};
}
static int SDL_GetMouseState(void *x,void *y) {return 0;}
static bool qemu_console_is_graphic(int con) {return true;}
static bool qemu_input_is_absolute(int con) {return true;}
static void sdl_grab_start(struct sdl2_console *s) {}
static void sdl_grab_end(struct sdl2_console *s) {}
static int surface_width(Surface *s) {return s->w;}
static int surface_height(Surface *s) {return s->h;}
static void sdl_send_mouse_event(struct sdl2_console *s,int dx,int dy,int x,int y,int state) {
    sent++;last_x=x;last_y=y;
}
''' + lookup + handlers + r'''
int main(void) {
    sdl2_console[0].surface=&surface; /* inactive secondary, no SDL window */
    sdl2_console[1].surface=&surface;sdl2_console[1].real_window=&window;
    assert(!get_scon_from_window(0));
    assert(!get_scon_from_window(99));
    assert(get_scon_from_window(11)==&sdl2_console[1]);
    SDL_Event ev={.type=SDL_MOUSEBUTTONDOWN,.motion={.windowID=99,.x=50,.y=25},
        .button={.windowID=99,.x=20,.y=10,.button=1}};
    handle_mousemotion(&ev);handle_mousebutton(&ev);assert(sent==0);
    ev.motion.windowID=ev.button.windowID=11;
    window.w=0;handle_mousemotion(&ev);handle_mousebutton(&ev);assert(sent==0);
    window.w=320;window.h=0;handle_mousemotion(&ev);handle_mousebutton(&ev);assert(sent==0);
    window.h=200;sdl2_console[1].surface=NULL;
    handle_mousemotion(&ev);handle_mousebutton(&ev);assert(sent==0);
    sdl2_console[1].surface=&surface;
    handle_mousemotion(&ev);assert(sent==1 && last_x==100 && last_y==50);
    handle_mousebutton(&ev);assert(sent==2 && last_x==40 && last_y==20);
    /* A full screen window one line taller than its monitor, the line on
     * top: the guest is shown below it at its own size, and the pointer is
     * over the pixel it points at. */
    window=(SDL_Window){640,401};shown=(SDL_Rect){0,1,640,400};
    ev.motion.x=50;ev.motion.y=25;ev.button.x=639;ev.button.y=400;
    handle_mousemotion(&ev);assert(sent==3 && last_x==50 && last_y==24);
    handle_mousebutton(&ev);assert(sent==4 && last_x==639 && last_y==399);
    /* The line itself belongs to the guest's first row, not to one above it. */
    ev.motion.y=0;handle_mousemotion(&ev);assert(sent==5 && last_y==0);
    /* A column on the left, and one on the right. */
    window=(SDL_Window){641,400};shown=(SDL_Rect){1,0,640,400};
    ev.motion.x=1;ev.motion.y=399;handle_mousemotion(&ev);assert(last_x==0 && last_y==399);
    ev.motion.x=0;handle_mousemotion(&ev);assert(last_x==0);
    shown=(SDL_Rect){0,0,640,400};
    ev.motion.x=639;handle_mousemotion(&ev);assert(last_x==639);
    ev.motion.x=640;handle_mousemotion(&ev);assert(last_x==639);
    /* A guest a few pixels smaller than its window, drawn in the middle. */
    window=(SDL_Window){645,409};shown=(SDL_Rect){2,4,640,400};
    ev.motion.x=52;ev.motion.y=29;handle_mousemotion(&ev);assert(last_x==50 && last_y==25);
    ev.button.x=644;ev.button.y=408;handle_mousebutton(&ev);assert(last_x==639 && last_y==399);
    ev.motion.x=0;ev.motion.y=0;handle_mousemotion(&ev);assert(last_x==0 && last_y==0);
    return 0;
}
'''
with tempfile.TemporaryDirectory(prefix='tryomarchy-sdl-input-') as temporary:
    root = Path(temporary)
    (root / 'test.c').write_text(harness, encoding='utf-8')
    subprocess.run(['gcc', '-std=gnu11', '-O2', str(root / 'test.c'),
                    '-o', str(root / 'test.exe')], check=True)
    subprocess.run([str(root / 'test.exe')], check=True)
print('ok - stale SDL ids, zero-size windows, missing surfaces, pointer scaling and the guest area of a grown full screen window')
