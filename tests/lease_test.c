#include "lease.h"

#include <assert.h>

int main(void)
{
    struct fl_lease lease = {0};
    struct fl_sample first = {.sampled_at = 100, .generation = 1, .sequence = 10};
    struct fl_sample fresh = {.sampled_at = 150, .generation = 1, .sequence = 11};
    assert(!fl_lease_authorize(&lease, FL_RENEW, 1, first, 1, 110, 80));
    assert(fl_lease_authorize(&lease, FL_MOVE, 1, first, 1, 110, 80));
    assert(lease.deadline == 180);
    assert(!fl_lease_authorize(&lease, FL_RENEW, 1, fresh, 1, 160, 80));
    assert(!fl_lease_authorize(&lease, FL_RENEW, 2, first, 1, 160, 80));
    assert(!fl_lease_authorize(&lease, FL_RENEW, 2, fresh, 2, 160, 80));
    assert(!fl_lease_authorize(&lease, FL_RENEW, 2, fresh, 1, 149, 80));
    assert(lease.deadline == 180);
    assert(fl_lease_authorize(&lease, FL_RENEW, 2, fresh, 1, 170, 80));
    assert(lease.deadline == 230);
    assert(!fl_lease_expired(&lease, 229));
    assert(fl_lease_expired(&lease, 230));

    struct fl_sample after_stop = {.sampled_at = 240, .generation = 2, .sequence = 1};
    assert(!fl_lease_authorize(&lease, FL_RENEW, 3, after_stop, 2, 240, 80));
    fl_lease_latch(&lease, 240);
    fl_lease_latch(&lease, 241);
    assert(lease.deadline == 0 && lease.latched_at == 240);
    assert(!fl_lease_authorize(&lease, FL_REARM_MOVE, 3, after_stop, 2, 250, 80));
    after_stop.sampled_at = 251;
    assert(!fl_lease_authorize(&lease, FL_MOVE, 3, after_stop, 2, 252, 80));
    assert(!fl_lease_authorize(&lease, FL_RENEW, 3, after_stop, 2, 252, 80));
    assert(!fl_lease_authorize(&lease, FL_REARM_MOVE, 3, after_stop, 2, 331, 80));
    assert(fl_lease_authorize(&lease, FL_REARM_MOVE, 3, after_stop, 2, 252, 80));
    assert(lease.deadline == 331 && lease.latched_at == 0);
    return 0;
}
