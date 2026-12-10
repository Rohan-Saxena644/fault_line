#ifndef FAULTLINE_LEASE_H
#define FAULTLINE_LEASE_H

#include <stdbool.h>
#include <stdint.h>

enum fl_command { FL_READ = 0x8001, FL_MOVE, FL_STOP, FL_RENEW, FL_REARM_MOVE };

struct fl_sample {
    uint64_t sampled_at;
    uint32_t generation;
    uint32_t sequence;
};

struct fl_lease {
    struct fl_sample sample;
    uint64_t deadline;
    uint64_t latched_at;
    uint32_t request;
};

bool fl_lease_expired(const struct fl_lease *, uint64_t now);
void fl_lease_latch(struct fl_lease *, uint64_t now);
bool fl_lease_authorize(struct fl_lease *, enum fl_command, uint32_t request, struct fl_sample,
                        uint32_t sensor_generation, uint64_t now, uint64_t duration);

#endif
