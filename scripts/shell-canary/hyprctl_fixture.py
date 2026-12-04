#!/usr/bin/env python3
"""Empty compositor data and neutral night-light state used under Sway.

This is test state, not a Hyprland integration test. Unknown queries fail and
are recorded so expanding the shell's dependency surface needs review.
"""
import json
from pathlib import Path
import re
import sys

QUERIES = {
    ('-j', 'clients'): [],
    ('-j', 'devices'): {'keyboards': []},
    ('devices', '-j'): {'keyboards': []},
    ('-j', 'monitors'): [],
    ('-j', 'layers'): {},
    ('-j', 'instances'): [],
    ('-j', 'getoption', 'input:kb_layout'): {'option': 'input:kb_layout', 'str': 'us'},
    ('-j', 'getoption', 'input:kb_variant'): {'option': 'input:kb_variant', 'str': ''},
    ('monitors', '-j'): [],
    ('monitors', 'all', '-j'): [],
    ('hyprsunset', 'temperature'): 6500,
    ('-j', 'getoption', 'decoration:rounding'): {'int': 0},
    ('-j', 'getoption', 'general:gaps_out'): {'custom': '0 0 0 0'},
    # Omarchy 4.5: reduced-motion check and the workspace layout indicator.
    ('-j', 'getoption', 'animations:enabled'): {'bool': True, 'set': True},
    ('getoption', 'general.layout', '-j'): {'str': 'dwindle', 'set': True},
    ('activeworkspace', '-j'): {'id': 1, 'name': '1', 'tiledLayout': 'dwindle'},
    # The background intro hands the cursor back when it ends (fire and forget).
    ('eval', 'if omarchy_startup_cursor_restore then omarchy_startup_cursor_restore() end'): 'ok',
}


KEYBINDINGS = ('--batch', 'j/getoption input:kb_layout ; j/getoption input:kb_variant ; devices ; binds')
STYLE = ('-j', '--batch', 'getoption decoration:rounding ; getoption general:gaps_out ; getoption animations:enabled')
CAPTURE_PREFIX = 'omarchy_closed_capture_owners = omarchy_closed_capture_owners or {}; '
CAPTURE_DISABLE = ('hl.window_rule({ name = "omarchy-remote-screen-share", match = { class = ".*" }, '
                   'no_screen_share = false, enabled = false }); end')
CAPTURE_SETUP = re.compile(
    r'if not omarchy_closed_capture_owners\[(?P<owner>"[0-9]+-[a-z0-9]+")\] then '
    r'omarchy_capture_owner = (?P=owner); '
)
CAPTURE_TEARDOWN = re.compile(
    r'omarchy_closed_capture_owners\[(?P<owner>"[0-9]+-[a-z0-9]+")\] = true; '
    r'if omarchy_capture_owner == (?P=owner) then '
)


def response(args):
    """Return the Sway fixture's Hyprland reply, or None for an unknown query."""
    if args in QUERIES:
        return json.dumps(QUERIES[args])
    if args == ('binds',):
        return ''
    if args == ('devices',):
        return 'Keyboards:'
    if args == KEYBINDINGS:
        return '\n\n'.join((response(('-j', 'getoption', 'input:kb_layout')),
                            response(('-j', 'getoption', 'input:kb_variant')),
                            response(('devices',)), response(('binds',))))
    if args == STYLE:
        return '\n\n'.join(json.dumps({'option': option, **QUERIES[('-j', 'getoption', option)]})
                           for option in ('decoration:rounding', 'general:gaps_out', 'animations:enabled'))
    if len(args) == 2 and args[0] == 'eval':
        lua = args[1]
        if lua.startswith(CAPTURE_PREFIX) and lua.endswith(CAPTURE_DISABLE):
            middle = lua[len(CAPTURE_PREFIX):-len(CAPTURE_DISABLE)]
            if CAPTURE_SETUP.fullmatch(middle) or CAPTURE_TEARDOWN.fullmatch(middle):
                return 'ok'
    return None


def main():
    args = tuple(sys.argv[1:])
    with Path('/results/hyprctl-fixture.log').open('a') as log:
        log.write(json.dumps(args) + '\n')
    payload = response(args)
    if payload is None:
        print('Unsupported headless hyprctl query: ' + repr(args), file=sys.stderr)
        return 1
    print(payload)
    return 0


if __name__ == '__main__':
    raise SystemExit(main())
