#!/usr/bin/env python3
"""Exercise the Windows launcher watcher and ACPI button against a fake clock."""
import argparse
from pathlib import Path
import subprocess
import tempfile


parser = argparse.ArgumentParser()
parser.add_argument('source', type=Path)
root = parser.parse_args().source
runstate = (root / 'system/runstate.c').read_text(encoding='utf-8')
acpi = (root / 'hw/acpi/core.c').read_text(encoding='utf-8')


def section(text, first, last):
    start = text.index(first)
    return text[start:text.index(last, start)]


watcher = section(runstate, 'static bool launcher_power_button_pending;', 'int qemu_main_loop(void)')
button = section(acpi, 'static void acpi_pm1_evt_write_en(', 'void acpi_pm1_evt_reset(')
harness = r'''
#include <assert.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdlib.h>
#include <stdio.h>
#ifndef _WIN32
#define _WIN32
#endif
#define MIN(a, b) ((a) < (b) ? (a) : (b))
typedef void *HANDLE;
typedef unsigned long DWORD;
typedef struct {
    void (*callback)(void *opaque);
    void *opaque;
    int64_t deadline;
} QEMUTimer;
typedef struct {
    struct { struct { uint16_t en, sts; } evt; } pm1;
    struct { void (*update_sci)(void *opaque); } tmr;
} ACPIREGS;
enum { WAIT_OBJECT_0, WAIT_TIMEOUT, QEMU_CLOCK_REALTIME,
       RUN_STATE_PAUSED, RUN_STATE_IO_ERROR, RUN_STATE_SUSPENDED,
       QEMU_WAKEUP_REASON_OTHER, QEMU_WAKEUP_REASON_RTC, QEMU_WAKEUP_REASON_PMTIMER };
#define ACPI_BITMASK_POWER_BUTTON_ENABLE 1
#define ACPI_BITMASK_POWER_BUTTON_STATUS 1
#define ACPI_BITMASK_RT_CLOCK_ENABLE 2
#define ACPI_BITMASK_TIMER_ENABLE 4
#define HANDLE_FLAG_INHERIT 1

static DWORD wait_result = WAIT_TIMEOUT;
static int64_t now;
static unsigned closed, requests, interrupts, quits;
static ACPIREGS acpi_regs;
static QEMUTimer *watch;

static DWORD WaitForSingleObject(HANDLE process, DWORD timeout)
{
    assert(process == (HANDLE)42 && timeout == 0);
    return wait_result;
}
static void timer_init_ms(QEMUTimer *timer, int clock,
                          void (*callback)(void *), void *opaque)
{
    assert(clock == QEMU_CLOCK_REALTIME);
    *timer = (QEMUTimer){callback, opaque, -1};
    watch = timer;
}
static void timer_mod(QEMUTimer *timer, int64_t deadline) { timer->deadline = deadline; }
static void timer_del(QEMUTimer *timer) { timer->deadline = -1; }
static int64_t qemu_clock_get_ms(int clock) { return now; }
static void CloseHandle(HANDLE process) { assert(process == (HANDLE)42); closed++; }
static void SetHandleInformation(HANDLE process, unsigned mask, unsigned flags) {}
static const char *g_getenv(const char *key) { return "42"; }
static int qemu_strtou64(const char *text, const char **end, int base, uint64_t *value)
{
    *value = strtoull(text, NULL, base);
    return 0;
}
static void error_report(const char *reason) {}
static bool shutdown_pending, reset_pending;
static bool qemu_shutdown_requested_get(void) { return shutdown_pending; }
static bool qemu_reset_requested_get(void) { return reset_pending; }
static bool runstate_check(int state) { return false; }
static void qmp_cont(void *unused) {}
static void qmp_quit(void *unused) { quits++; }
static void qemu_system_wakeup_request(int reason, void *unused) {}
static void qemu_system_wakeup_enable(int reason, bool enabled) {}
static void update_sci(void *opaque) { assert(opaque == &acpi_regs); interrupts++; }
static void acpi_pm1_evt_power_down(ACPIREGS *ar);
static void qemu_system_powerdown(void)
{
    requests++;
    acpi_pm1_evt_power_down(&acpi_regs);
}

static void advance_to(int64_t tick)
{
    now = tick;
    if (watch->deadline >= 0 && watch->deadline <= now) {
        watch->deadline = -1;
        watch->callback(watch->opaque);
    }
}
''' + watcher + button + r'''
int main(void)
{
    acpi_regs.tmr.update_sci = update_sci;
    launcher_exit_watch();
    advance_to(0);
    assert(!requests && !quits && watch->deadline == 250);

    /* Firmware hasn't enabled the button yet. */
    wait_result = WAIT_OBJECT_0;
    advance_to(250);
    assert(closed == 1 && requests == 1 && !acpi_regs.pm1.evt.sts);
    advance_to(10250);
    assert(requests == 2 && !acpi_regs.pm1.evt.sts);
    acpi_pm1_evt_write_en(&acpi_regs, ACPI_BITMASK_POWER_BUTTON_ENABLE);
    assert(acpi_regs.pm1.evt.sts & ACPI_BITMASK_POWER_BUTTON_STATUS);
    acpi_regs.pm1.evt.sts = 0;  /* Guest consumed the press. */
    acpi_pm1_evt_write_en(&acpi_regs, ACPI_BITMASK_POWER_BUTTON_ENABLE);
    assert(!acpi_regs.pm1.evt.sts && requests == 2);

    /* Once the userspace handler is listening, a fresh request reaches it. */
    advance_to(20249);
    assert(requests == 2);
    advance_to(20250);
    assert(requests == 3 && interrupts == 1);
    assert(acpi_regs.pm1.evt.sts & ACPI_BITMASK_POWER_BUTTON_STATUS);
    acpi_regs.pm1.evt.sts = 0;

    /* If the guest never powers off, use ordinary QEMU cleanup at 90 s. */
    advance_to(90249);
    assert(!quits && requests == 4 && interrupts == 2);
    shutdown_pending = true;
    advance_to(90250);
    assert(!quits && "do not replace a queued guest shutdown");
    shutdown_pending = false;
    reset_pending = true;
    advance_to(90251);
    assert(!quits && "do not replace a queued reset");
    reset_pending = false;
    advance_to(90252);
    assert(quits == 1 && watch->deadline == -1);

    /* A launcher exit after userspace gets the same single press immediately. */
    launcher_exit_watch();
    advance_to(90252);
    assert(closed == 2 && requests == 5 && interrupts == 3);
    assert(acpi_regs.pm1.evt.sts & ACPI_BITMASK_POWER_BUTTON_STATUS);
    acpi_regs.pm1.evt.sts = 0;
    acpi_pm1_evt_write_en(&acpi_regs, ACPI_BITMASK_POWER_BUTTON_ENABLE);
    assert(!acpi_regs.pm1.evt.sts);
    puts("launcher powerdown assertions completed");
    return 0;
}
'''
with tempfile.TemporaryDirectory(prefix='tryomarchy-launcher-powerdown-') as temporary:
    root = Path(temporary)
    (root / 'test.c').write_text(harness, encoding='utf-8')
    binary = root / 'test.exe'
    subprocess.run(['gcc', '-std=gnu11', '-O2', str(root / 'test.c'),
                    '-o', str(binary)], check=True)
    completion = subprocess.check_output([str(binary)], text=True)
    if completion.strip() != "launcher powerdown assertions completed":
        raise SystemExit("launcher powerdown harness did not finish its assertions")
print('ok - launcher exit survives masked ACPI, reaches late userspace and has a 90 s quit fallback')
