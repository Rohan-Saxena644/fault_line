#ifndef FAULTLINE_PROBE_H
#define FAULTLINE_PROBE_H

#include <errno.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <time.h>

#define NS_PER_MS UINT64_C(1000000)

enum { PROBE_VALUE = 41, PROBE_DELAY_MS = 1600, PROBE_BUDGET_MS = 400 };

static inline uint64_t monotonic_ms(void)
{
    struct timespec now;
    if (clock_gettime(CLOCK_MONOTONIC, &now) == -1) {
        perror("clock_gettime");
        exit(EXIT_FAILURE);
    }
    return (uint64_t)now.tv_sec * UINT64_C(1000) + (uint64_t)now.tv_nsec / NS_PER_MS;
}

#endif
