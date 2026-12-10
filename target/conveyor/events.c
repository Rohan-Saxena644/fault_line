#include "conveyor.h"

#include <errno.h>
#include <limits.h>
#include <stdio.h>
#include <stdlib.h>
#include <time.h>
#include <unistd.h>

_Static_assert(sizeof(struct fl_event) <= _POSIX_PIPE_BUF, "event must be an atomic pipe write");
_Static_assert(ATOMIC_INT_LOCK_FREE == 2, "shared counters need lock-free unsigned atomics");

uint64_t fl_now(void)
{
    struct timespec now;
    if (clock_gettime(CLOCK_MONOTONIC, &now) == -1) {
        perror("clock_gettime");
        abort();
    }
    return (uint64_t)now.tv_sec * UINT64_C(1000000000) + (uint64_t)now.tv_nsec;
}

int fl_sleep(unsigned ms)
{
    struct timespec remaining = { .tv_sec = ms / 1000, .tv_nsec = (long)(ms % 1000) * 1000000L };
    while (nanosleep(&remaining, &remaining) == -1) {
        if (errno != EINTR) {
            perror("nanosleep");
            return -1;
        }
    }
    return 0;
}

struct fl_event fl_event(const struct fl_context *ctx, enum fl_kind kind, uint32_t request, uint32_t value)
{
    return (struct fl_event){
        .mono_ns = fl_now(), .pid = getpid(), .request = request, .value = value,
        .generation = ctx->generation, .role = ctx->role, .kind = kind,
    };
}

void fl_publish(const struct fl_context *ctx, struct fl_event event)
{
    ssize_t n;
    do {
        n = write(ctx->events, &event, sizeof(event));
    } while (n == -1 && errno == EINTR);
    if (n != (ssize_t)sizeof(event)) {
        atomic_fetch_add_explicit(&ctx->shared->dropped[ctx->role], 1, memory_order_relaxed);
    }
}

void fl_emit(const struct fl_context *ctx, enum fl_kind kind, uint32_t request, uint32_t value)
{
    fl_publish(ctx, fl_event(ctx, kind, request, value));
}
