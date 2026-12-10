#ifndef FAULTLINE_CONVEYOR_H
#define FAULTLINE_CONVEYOR_H

#include "lease.h"

#include <stdatomic.h>
#include <stdbool.h>
#include <stdint.h>
#include <sys/types.h>

#define FL_NS_PER_MS UINT64_C(1000000)
#define FL_RUN_ID_MAX 64

enum fl_role { FL_SUPERVISOR, FL_SENSOR, FL_CONTROLLER, FL_ACTUATOR, FL_ROLE_COUNT };

enum fl_kind {
    FL_RUN_STARTED, FL_CLEANUP_STARTED, FL_RUN_ENDED, FL_PROCESS_STARTED, FL_PROCESS_READY, FL_PROCESS_EXITED,
    FL_SENSOR_REQUEST, FL_REQUEST_RECEIVED, FL_SENSOR_REPLY, FL_FAULT_ARMED,
    FL_FAULT_APPLIED, FL_LATE_REPLY, FL_REQUEST_TIMEOUT, FL_SENSOR_UNAVAILABLE,
    FL_STALE_REJECTED, FL_STOP_REQUEST, FL_ACTUATOR_STOP_ACK, FL_ACTUATOR_STATE,
    FL_CONTROLLER_STATE, FL_READY_TO_REARM, FL_REARM_ACCEPTED, FL_REARM_REJECTED, FL_REARMED,
    FL_RECEIVE_PAUSED, FL_RECEIVE_RESUMED, FL_SENSOR_TERMINATED, FL_CONTROLLER_TERMINATED,
    FL_SENSOR_CONNECTED, FL_STALE_SENT, FL_LEASE_GRANTED, FL_LEASE_REJECTED, FL_WATCHDOG_EXPIRED, FL_ACTUATOR_STOPPED,
    FL_KIND_COUNT,
};

enum fl_state { FL_STARTING, FL_RUNNING, FL_FAULTED, FL_STOPPED, FL_RECOVERING, FL_READY };
enum fl_cleanup { FL_COMPLETED, FL_HARNESS_TIMEOUT, FL_USER_STOP, FL_AGENT_ERROR };
enum fl_rearm { FL_REARM_UNAVAILABLE, FL_REARM_AVAILABLE, FL_REARM_REQUESTED };
enum fl_scenario { FL_HEALTHY, FL_DELAY_REPLY, FL_DELAY_RECEIVE, FL_SENSOR_EXIT, FL_STALE_READING, FL_CONTROLLER_EXIT };

enum { FL_LAST_SENSOR_GENERATION = 2, FL_FAULT_AFTER_READS = 3 };

struct fl_endpoint {
    pid_t pid;
    int channel;
    uint32_t generation;
};

struct fl_reading {
    struct fl_sample sample;
    uint32_t request_id;
    uint32_t position_mm;
    uint32_t obstructed;
};

struct fl_config {
    char id[FL_RUN_ID_MAX + 1];
    unsigned sensor_timeout_ms;
    unsigned sensor_delay_ms;
    unsigned run_limit_ms;
    unsigned lease_ms;
    enum fl_scenario scenario;
    bool auto_inject;
};

struct fl_shared {
    atomic_uint dropped[FL_ROLE_COUNT];
    atomic_uint delay_armed;
    atomic_uint rearm;
    atomic_uint sensor_generation;
    struct fl_endpoint sensors[FL_LAST_SENSOR_GENERATION];
    atomic_uint retired_reading_available;
    struct fl_reading retired_reading;
};

struct fl_event {
    uint64_t mono_ns;
    pid_t pid;
    uint32_t request;
    uint32_t value;
    uint32_t generation;
    enum fl_role role;
    enum fl_kind kind;
    uint32_t reading_seq;
    uint32_t reading_generation;
    uint64_t lease_deadline;
    uint64_t sampled_at;
    pid_t target_pid;
    int signal;
    bool moving;
};

struct fl_context {
    const struct fl_config *config;
    struct fl_shared *shared;
    int events;
    enum fl_role role;
    uint32_t generation;
};

uint64_t fl_now(void);
int fl_sleep(unsigned ms);
struct fl_event fl_event(const struct fl_context *, enum fl_kind, uint32_t request, uint32_t value);
void fl_publish(const struct fl_context *, struct fl_event);
void fl_emit(const struct fl_context *, enum fl_kind, uint32_t request, uint32_t value);

int fl_sensor(const struct fl_context *);
int fl_actuator(const struct fl_context *);
int fl_controller(const struct fl_context *, struct fl_endpoint actuator);

#endif
