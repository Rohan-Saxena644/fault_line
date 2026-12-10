#include "conveyor.h"

#include <errno.h>
#include <stdio.h>
#include <sys/neutrino.h>
#include <time.h>

enum { ACTUATOR_TIMEOUT_MS = 60, ACTUATOR_PERIOD_MS = 100, SENSOR_PERIOD_MS = 100, STOP_ATTEMPTS = 3 };

struct request {
    uint16_t type;
    uint16_t reserved;
    uint32_t id;
    struct fl_sample sample;
};

struct sensor_link {
    int connection;
    uint32_t generation;
    uint32_t last_sequence;
};

static int attach(struct fl_endpoint endpoint)
{
    return ConnectAttach(0, endpoint.pid, endpoint.channel, _NTO_SIDE_CHANNEL, _NTO_COF_CLOEXEC);
}

static int create_service(const struct fl_context *ctx)
{
    /* A cancelled read has no side effects. Let the kernel release the client
       in REPLY state, including when the sensor is asleep. */
    int channel = ChannelCreate(_NTO_CHF_DISCONNECT);
    if (channel == -1) {
        perror("ChannelCreate");
    } else {
        fl_emit(ctx, FL_PROCESS_READY, 0, (unsigned)channel);
    }
    return channel;
}

static rcvid_t receive_request(int channel, struct request *request, uint64_t deadline, int reply_size)
{
    union {
        struct _pulse pulse;
        struct request request;
    } input;
    struct _msg_info info;
    if (deadline && TimerTimeout(CLOCK_MONOTONIC, _NTO_TIMEOUT_RECEIVE | TIMER_ABSTIME,
                                 NULL, &deadline, NULL) == -1) {
        return -1;
    }
    rcvid_t rcvid = MsgReceive(channel, &input, sizeof(input), &info);
    if (rcvid <= 0) {
        if (rcvid == 0 && input.pulse.code == _PULSE_CODE_DISCONNECT && ConnectDetach(input.pulse.scoid) == -1) {
            return -1;
        }
        return rcvid;
    }
    if (info.msglen != (int)sizeof(*request) || info.srcmsglen != (int)sizeof(*request) ||
        info.dstmsglen != reply_size || input.request.reserved != 0 || input.request.id == 0) {
        return MsgError(rcvid, EINVAL) == -1 && errno != ESRCH ? -1 : 0;
    }
    *request = input.request;
    return rcvid;
}

static int send_request(int connection, unsigned ms, const struct request *request, struct fl_reading *reading)
{
    uint64_t ns = ms * FL_NS_PER_MS;
    size_t reply_size = reading == NULL ? 0 : sizeof(*reading);
    if (ms && TimerTimeout(CLOCK_MONOTONIC, _NTO_TIMEOUT_SEND | _NTO_TIMEOUT_REPLY, NULL, &ns, NULL) == -1) {
        return errno;
    }
    long result = MsgSend(connection, request, sizeof(*request), reading, reply_size);
    return result == -1 ? errno : (result == 0 ? 0 : EPROTO);
}

static struct fl_event reading_event(const struct fl_context *ctx, enum fl_kind kind, struct fl_reading reading)
{
    struct fl_event event = fl_event(ctx, kind, reading.request_id, reading.position_mm);
    event.reading_generation = reading.sample.generation;
    event.reading_seq = reading.sample.sequence;
    event.sampled_at = reading.sample.sampled_at;
    return event;
}

int fl_sensor(const struct fl_context *ctx)
{
    int channel = create_service(ctx);
    if (channel == -1) {
        return 1;
    }
    uint32_t sequence = 0;
    struct fl_reading last_reply = {0};
    for (;;) {
        struct request request;
        rcvid_t rcvid = receive_request(channel, &request, 0, sizeof(struct fl_reading));
        if (rcvid == 0 || (rcvid == -1 && errno == EINTR)) {
            continue;
        }
        if (rcvid == -1) {
            perror("sensor MsgReceive");
            break;
        }
        if (request.type != FL_READ) {
            (void)MsgError(rcvid, EINVAL);
            continue;
        }
        fl_emit(ctx, FL_REQUEST_RECEIVED, request.id, 0);
        ++sequence;
        struct fl_reading reading = {
            .sample = {.sampled_at = fl_now(), .generation = ctx->generation, .sequence = sequence},
            .request_id = request.id, .position_mm = (sequence * 25) % 2000,
        };
        bool stale = ctx->config->scenario == FL_STALE_READING && ctx->generation == FL_LAST_SENSOR_GENERATION && sequence == 1;
        if (stale) {
            if (!atomic_load_explicit(&ctx->shared->retired_reading_available, memory_order_acquire)) {
                fprintf(stderr, "retired sensor reading is missing\n");
                break;
            }
            reading = ctx->shared->retired_reading;
            reading.request_id = request.id;
        }
        if (atomic_exchange_explicit(&ctx->shared->delay_armed, 0, memory_order_acq_rel)) {
            if (ctx->config->scenario == FL_STALE_READING) {
                if (!last_reply.sample.sequence) {
                    fprintf(stderr, "sensor has no previous successful reading\n");
                    break;
                }
                ctx->shared->retired_reading = last_reply;
                atomic_store_explicit(&ctx->shared->retired_reading_available, 1, memory_order_release);
            }
            fl_emit(ctx, FL_FAULT_APPLIED, request.id, 0);
            unsigned delay = ctx->config->scenario == FL_DELAY_REPLY ? ctx->config->sensor_delay_ms : ctx->config->run_limit_ms;
            if (fl_sleep(delay) == -1) {
                break;
            }
        }
        struct fl_event offered;
        if (stale) {
            offered = reading_event(ctx, FL_STALE_SENT, reading);
        }
        if (MsgReply(rcvid, 0, &reading, sizeof(reading)) == -1) {
            if (errno != ESRCH) {
                perror("sensor MsgReply");
                break;
            }
            fl_emit(ctx, FL_LATE_REPLY, request.id, 0);
        } else if (stale) {
            fl_publish(ctx, offered);
        } else {
            last_reply = reading;
        }
        if (ctx->config->scenario == FL_DELAY_RECEIVE && sequence == FL_FAULT_AFTER_READS) {
            fl_emit(ctx, FL_RECEIVE_PAUSED, request.id + 1, 0);
            if (fl_sleep(ctx->config->sensor_delay_ms) == -1) {
                break;
            }
            fl_emit(ctx, FL_RECEIVE_RESUMED, request.id + 1, 0);
        }
    }
    (void)ChannelDestroy(channel);
    return 1;
}

struct belt {
    bool moving;
    uint32_t position_um;
    uint64_t updated_at;
};

static bool update_belt(const struct fl_context *ctx, struct belt *belt, struct fl_lease *lease, uint64_t now)
{
    if (belt->moving) {
        belt->position_um = (belt->position_um + (now - belt->updated_at) / 4000) % 2000000;
    }
    belt->updated_at = now;
    if (!fl_lease_expired(lease, now)) {
        return false;
    }
    uint64_t deadline = lease->deadline;
    belt->moving = false;
    fl_lease_latch(lease, now);
    struct fl_event event = fl_event(ctx, FL_WATCHDOG_EXPIRED, lease->request, 0);
    event.lease_deadline = deadline;
    fl_publish(ctx, event);
    return true;
}

int fl_actuator(const struct fl_context *ctx)
{
    int channel = create_service(ctx);
    if (channel == -1) {
        return 1;
    }
    struct fl_lease lease = {0};
    uint64_t lease_duration = ctx->config->lease_ms * FL_NS_PER_MS;
    struct belt belt = {.updated_at = fl_now()};
    uint64_t next_sample = belt.updated_at;
    for (;;) {
        uint64_t now = fl_now();
        if (update_belt(ctx, &belt, &lease, now) || now >= next_sample) {
            struct fl_event event = fl_event(ctx, FL_ACTUATOR_STATE, 0, belt.position_um / 1000);
            event.moving = belt.moving;
            fl_publish(ctx, event);
            next_sample = now + ACTUATOR_PERIOD_MS * FL_NS_PER_MS;
        }

        struct request request;
        uint64_t deadline = lease.deadline && lease.deadline < next_sample ? lease.deadline : next_sample;
        rcvid_t rcvid = receive_request(channel, &request, deadline, 0);
        if (rcvid == 0 || (rcvid == -1 && (errno == ETIMEDOUT || errno == EINTR))) {
            continue;
        }
        if (rcvid == -1) {
            perror("actuator MsgReceive");
            break;
        }
        now = fl_now();
        if (update_belt(ctx, &belt, &lease, now)) {
            next_sample = now;
        }

        bool was_moving = belt.moving;
        if (request.type == FL_STOP) {
            belt.moving = false;
            if (lease_duration) {
                fl_lease_latch(&lease, now);
            }
            if (was_moving) {
                fl_emit(ctx, FL_ACTUATOR_STOPPED, request.id, 0);
            }
        } else if (lease_duration) {
            uint32_t generation = atomic_load_explicit(&ctx->shared->sensor_generation, memory_order_acquire);
            if (!fl_lease_authorize(&lease, request.type, request.id, request.sample, generation, now, lease_duration)) {
                fl_emit(ctx, FL_LEASE_REJECTED, request.id, 0);
                (void)MsgError(rcvid, ESTALE);
                continue;
            }
            belt.moving = true;
            struct fl_event event = fl_event(ctx, FL_LEASE_GRANTED, request.id, 0);
            event.lease_deadline = lease.deadline;
            event.reading_generation = lease.sample.generation;
            event.reading_seq = lease.sample.sequence;
            event.sampled_at = lease.sample.sampled_at;
            fl_publish(ctx, event);
        } else if (request.type == FL_MOVE) {
            belt.moving = true;
        } else {
            (void)MsgError(rcvid, EINVAL);
            continue;
        }
        if (MsgReply(rcvid, 0, NULL, 0) == -1) {
            if (errno != ESRCH) {
                perror("actuator MsgReply");
                break;
            }
        } else if (request.type == FL_STOP) {
            fl_emit(ctx, FL_ACTUATOR_STOP_ACK, request.id, 0);
        }
        if (belt.moving != was_moving) {
            next_sample = now;
        }
    }
    (void)ChannelDestroy(channel);
    return 1;
}

static int stop_actuator(const struct fl_context *ctx, int actuator, uint32_t cause)
{
    struct request stop = { .type = FL_STOP, .id = cause };
    fl_emit(ctx, FL_STOP_REQUEST, cause, 0);
    for (unsigned i = 0; i < STOP_ATTEMPTS; ++i) {
        if (send_request(actuator, ACTUATOR_TIMEOUT_MS, &stop, NULL) == 0) {
            return 0;
        }
    }
    return -1;
}

static void set_state(const struct fl_context *ctx, enum fl_state state)
{
    atomic_store_explicit(&ctx->shared->rearm, state == FL_READY ? FL_REARM_AVAILABLE : FL_REARM_UNAVAILABLE,
                          memory_order_release);
    fl_emit(ctx, FL_CONTROLLER_STATE, 0, state);
}

static bool take_rearm(const struct fl_context *ctx)
{
    unsigned requested = FL_REARM_REQUESTED;
    return atomic_compare_exchange_strong(&ctx->shared->rearm, &requested, FL_REARM_UNAVAILABLE);
}

static int read_sensor(const struct fl_context *ctx, struct sensor_link *sensor,
                       const struct request *request, struct fl_reading *reading)
{
    uint32_t generation = atomic_load_explicit(&ctx->shared->sensor_generation, memory_order_acquire);
    if (generation == 0) {
        if (sensor->connection != -1) {
            (void)ConnectDetach(sensor->connection);
            sensor->connection = -1;
        }
        return ESRCH;
    }
    if (sensor->generation != generation || sensor->connection == -1) {
        if (sensor->connection != -1) {
            (void)ConnectDetach(sensor->connection);
        }
        sensor->connection = attach(ctx->shared->sensors[generation - 1]);
        if (sensor->connection == -1) {
            return errno;
        }
        if (sensor->generation != generation) {
            sensor->last_sequence = 0;
        }
        sensor->generation = generation;
        struct fl_event event = fl_event(ctx, FL_SENSOR_CONNECTED, request->id, 0);
        event.reading_generation = generation;
        fl_publish(ctx, event);
    }
    int status = send_request(sensor->connection, ctx->config->sensor_timeout_ms, request, reading);
    if (status == EBADF || status == ESRCH) {
        (void)ConnectDetach(sensor->connection);
        sensor->connection = -1;
    }
    return status;
}

static int control(const struct fl_context *ctx, struct sensor_link *sensor, int actuator)
{
    enum fl_state state = FL_STARTING;
    uint32_t id = 0, cause = 0;
    bool recovery_logged = false;
    bool protected = ctx->config->sensor_timeout_ms != 0;
    fl_emit(ctx, FL_PROCESS_READY, 0, 0);
    set_state(ctx, state);
    for (;;) {
        if (state == FL_STOPPED) {
            state = FL_RECOVERING;
            set_state(ctx, state);
        }

        struct request request = { .type = FL_READ, .id = ++id };
        struct fl_reading reading = {0};
        fl_emit(ctx, FL_SENSOR_REQUEST, id, 0);
        int status = read_sensor(ctx, sensor, &request, &reading);
        bool stale = reading.sample.generation != sensor->generation || reading.sample.sequence <= sensor->last_sequence;
        bool invalid = status || reading.request_id != id || reading.obstructed || reading.position_mm >= 2000;
        bool valid = !invalid && (!protected || !stale);

        if (status == ETIMEDOUT) {
            fl_emit(ctx, FL_REQUEST_TIMEOUT, id, 0);
        } else if (invalid) {
            fl_emit(ctx, FL_SENSOR_UNAVAILABLE, id, (uint32_t)status);
        } else {
            fl_publish(ctx, reading_event(ctx, valid ? FL_SENSOR_REPLY : FL_STALE_REJECTED, reading));
            if (valid) {
                sensor->last_sequence = reading.sample.sequence;
            }
        }

        if (valid && state == FL_RUNNING && ctx->config->lease_ms) {
            struct request renew = { .type = FL_RENEW, .id = id, .sample = reading.sample };
            valid = send_request(actuator, ACTUATOR_TIMEOUT_MS, &renew, NULL) == 0;
        }
        if (!valid && (state == FL_RUNNING || state == FL_STARTING)) {
            cause = id;
            recovery_logged = false;
            state = FL_FAULTED;
            set_state(ctx, state);
            if (stop_actuator(ctx, actuator, cause) == -1) {
                fprintf(stderr, "actuator stop was not acknowledged\n");
                return 1;
            }
            state = FL_STOPPED;
            set_state(ctx, state);
        } else if (!valid && state == FL_READY) {
            state = FL_RECOVERING;
            set_state(ctx, state);
        } else if (valid && state == FL_RECOVERING) {
            state = FL_READY;
            set_state(ctx, state);
            if (!recovery_logged) {
                fl_emit(ctx, FL_READY_TO_REARM, cause, 0);
                recovery_logged = true;
            }
        } else if (valid && (state == FL_STARTING ||
                             (state == FL_READY && take_rearm(ctx)))) {
            bool rearming = state == FL_READY;
            struct request move = { .type = rearming && ctx->config->lease_ms ? FL_REARM_MOVE : FL_MOVE,
                                    .id = id, .sample = reading.sample };
            if (send_request(actuator, ACTUATOR_TIMEOUT_MS, &move, NULL)) {
                fprintf(stderr, "actuator move was not acknowledged\n");
                return 1;
            }
            if (rearming) {
                fl_emit(ctx, FL_REARMED, cause, 0);
            }
            state = FL_RUNNING;
            set_state(ctx, state);
        }
        if (fl_sleep(SENSOR_PERIOD_MS) == -1) {
            return 1;
        }
    }
}

int fl_controller(const struct fl_context *ctx, struct fl_endpoint actuator)
{
    struct sensor_link sensor = {.connection = -1};
    int actuator_connection = attach(actuator);
    int result = 1;
    if (actuator_connection == -1) {
        perror("controller attach to actuator");
    } else {
        result = control(ctx, &sensor, actuator_connection);
    }
    if (sensor.connection != -1) {
        (void)ConnectDetach(sensor.connection);
    }
    if (actuator_connection != -1) {
        (void)ConnectDetach(actuator_connection);
    }
    return result;
}
