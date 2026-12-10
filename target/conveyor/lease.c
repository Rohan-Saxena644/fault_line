#include "lease.h"

bool fl_lease_expired(const struct fl_lease *lease, uint64_t now)
{
    return lease->deadline != 0 && now >= lease->deadline;
}

void fl_lease_latch(struct fl_lease *lease, uint64_t now)
{
    lease->deadline = 0;
    if (!lease->latched_at) {
        lease->latched_at = now;
    }
}

bool fl_lease_authorize(struct fl_lease *lease, enum fl_command command, uint32_t request,
                        struct fl_sample sample, uint32_t sensor_generation, uint64_t now, uint64_t duration)
{
    if (fl_lease_expired(lease, now) || request <= lease->request || sample.sequence == 0 ||
        sensor_generation == 0 || sample.generation != sensor_generation ||
        sample.sampled_at <= lease->sample.sampled_at || sample.sampled_at > now ||
        sample.sampled_at > UINT64_MAX - duration || now - sample.sampled_at >= duration ||
        (sample.generation == lease->sample.generation && sample.sequence <= lease->sample.sequence)) {
        return false;
    }
    switch (command) {
    case FL_MOVE:
        if (lease->deadline || lease->latched_at) {
            return false;
        }
        break;
    case FL_RENEW:
        if (!lease->deadline) {
            return false;
        }
        break;
    case FL_REARM_MOVE:
        if (!lease->latched_at || sample.sampled_at <= lease->latched_at) {
            return false;
        }
        break;
    default:
        return false;
    }
    lease->sample = sample;
    lease->deadline = sample.sampled_at + duration;
    lease->request = request;
    lease->latched_at = 0;
    return true;
}
