#include "conveyor.h"

#include <errno.h>
#include <stdio.h>
#include <sys/neutrino.h>
#include <time.h>

enum { FL_READ = 0x8001, FL_MOVE, FL_STOP };
enum { ACTUATOR_TIMEOUT_MS = 60, ACTUATOR_PERIOD_MS = 100, SENSOR_PERIOD_MS = 100, STOP_ATTEMPTS = 3 };

struct request {
    uint16_t type;
    uint16_t reserved;
    uint32_t id;
};

struct reading {
    uint32_t request_id;
    uint32_t generation;
    uint32_t sequence;
    uint32_t position_mm;
    uint32_t obstructed;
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

static rcvid_t receive_request(int channel, struct request *request, uint64_t deadline)
{
    for (;;) {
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
        if (rcvid == -1) {
            if (errno != EINTR) {
                return -1;
            }
            continue;
        }
        if (rcvid == 0) {
            if (input.pulse.code == _PULSE_CODE_DISCONNECT && ConnectDetach(input.pulse.scoid) == -1) {
                return -1;
            }
            continue;
        }
        if (info.msglen != (int)sizeof(*request) || info.srcmsglen != (int)sizeof(*request) ||
            input.request.reserved != 0 || input.request.id == 0) {
            (void)MsgError(rcvid, EINVAL);
            continue;
        }
        *request = input.request;
        return rcvid;
    }
}

static int send_request(int connection, unsigned ms, const struct request *request, struct reading *reading)
{
    uint64_t ns = ms * FL_NS_PER_MS;
    size_t reply_size = reading == NULL ? 0 : sizeof(*reading);
    if (ms && TimerTimeout(CLOCK_MONOTONIC, _NTO_TIMEOUT_SEND | _NTO_TIMEOUT_REPLY, NULL, &ns, NULL) == -1) {
        return errno;
    }
    long result = MsgSend(connection, request, sizeof(*request), reading, reply_size);
    return result == -1 ? errno : (result == 0 ? 0 : EPROTO);
}

int fl_sensor(const struct fl_context *ctx)
{
    int channel = create_service(ctx);
    if (channel == -1) {
        return 1;
    }
    uint32_t sequence = 0;
    for (;;) {
        struct request request;
        rcvid_t rcvid = receive_request(channel, &request, 0);
        if (rcvid == -1) {
            perror("sensor MsgReceive");
            break;
        }
        if (request.type != FL_READ) {
            (void)MsgError(rcvid, EINVAL);
            continue;
        }
        fl_emit(ctx, FL_REQUEST_RECEIVED, request.id, 0);
        struct reading reading = {
            .request_id = request.id, .generation = ctx->generation, .sequence = ++sequence,
            .position_mm = (sequence * 25) % 2000, .obstructed = 0,
        };
        if (atomic_exchange_explicit(&ctx->shared->delay_armed, 0, memory_order_acq_rel)) {
            fl_emit(ctx, FL_FAULT_APPLIED, request.id, 0);
            fl_sleep(ctx->config->sensor_delay_ms);
        }
        if (MsgReply(rcvid, 0, &reading, sizeof(reading)) == -1) {
            if (errno != ESRCH) {
                perror("sensor MsgReply");
                break;
            }
            fl_emit(ctx, FL_LATE_REPLY, request.id, 0);
        }
    }
    (void)ChannelDestroy(channel);
    return 1;
}

int fl_actuator(const struct fl_context *ctx)
{
    int channel = create_service(ctx);
    if (channel == -1) {
        return 1;
    }
    bool moving = false;
    uint32_t position_um = 0;
    uint64_t update = fl_now();
    uint64_t next_sample = update;
    for (;;) {
        uint64_t now = fl_now();
        if (moving) {
            position_um = (position_um + (now - update) / 4000) % 2000000;
        }
        update = now;
        if (now >= next_sample) {
            struct fl_event event = fl_event(ctx, FL_ACTUATOR_STATE, 0, position_um / 1000);
            event.moving = moving;
            fl_publish(ctx, event);
            next_sample = now + ACTUATOR_PERIOD_MS * FL_NS_PER_MS;
        }

        struct request request;
        rcvid_t rcvid = receive_request(channel, &request, next_sample);
        if (rcvid == -1 && errno == ETIMEDOUT) {
            continue;
        }
        if (rcvid == -1) {
            perror("actuator MsgReceive");
            break;
        }
        if (request.type != FL_MOVE && request.type != FL_STOP) {
            (void)MsgError(rcvid, EINVAL);
            continue;
        }
        // The mutation and the trace share the actuator's own clock and position.
        now = fl_now();
        if (moving) {
            position_um = (position_um + (now - update) / 4000) % 2000000;
        }
        update = now;
        moving = request.type == FL_MOVE;
        if (MsgReply(rcvid, 0, NULL, 0) == -1) {
            if (errno != ESRCH) {
                perror("actuator MsgReply");
                break;
            }
        } else if (!moving) {
            fl_emit(ctx, FL_ACTUATOR_STOP_ACK, request.id, 0);
        }
        next_sample = update;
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

static int control(const struct fl_context *ctx, int sensor, int actuator, uint32_t generation)
{
    enum fl_state state = FL_STARTING;
    uint32_t id = 0, cause = 0, last_sequence = 0;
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
        struct reading reading = {0};
        fl_emit(ctx, FL_SENSOR_REQUEST, id, 0);
        int status = send_request(sensor, ctx->config->sensor_timeout_ms, &request, &reading);
        bool stale = reading.generation != generation || reading.sequence <= last_sequence;
        bool valid = !status && reading.request_id == id && (!protected || !stale) && !reading.obstructed;

        if (status == ETIMEDOUT) {
            fl_emit(ctx, FL_REQUEST_TIMEOUT, id, 0);
        } else if (status || reading.request_id != id || reading.obstructed) {
            fl_emit(ctx, FL_SENSOR_UNAVAILABLE, id, 0);
        } else if (protected && stale) {
            fl_emit(ctx, FL_STALE_REJECTED, id, 0);
        } else {
            struct fl_event event = fl_event(ctx, FL_SENSOR_REPLY, id, reading.position_mm);
            event.reading_seq = reading.sequence;
            event.reading_generation = reading.generation;
            fl_publish(ctx, event);
            last_sequence = reading.sequence;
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
            struct request move = { .type = FL_MOVE, .id = id };
            if (send_request(actuator, ACTUATOR_TIMEOUT_MS, &move, NULL)) {
                fprintf(stderr, "actuator move was not acknowledged\n");
                return 1;
            }
            if (state == FL_READY) {
                fl_emit(ctx, FL_REARMED, cause, 0);
            }
            state = FL_RUNNING;
            set_state(ctx, state);
        }
        fl_sleep(SENSOR_PERIOD_MS);
    }
}

int fl_controller(const struct fl_context *ctx, struct fl_endpoint sensor, struct fl_endpoint actuator)
{
    int sensor_connection = attach(sensor);
    int actuator_connection = attach(actuator);
    int result = 1;
    if (sensor_connection == -1 || actuator_connection == -1) {
        fprintf(stderr, "controller could not attach to its services\n");
    } else {
        result = control(ctx, sensor_connection, actuator_connection, sensor.generation);
    }
    if (sensor_connection != -1) {
        (void)ConnectDetach(sensor_connection);
    }
    if (actuator_connection != -1) {
        (void)ConnectDetach(actuator_connection);
    }
    return result;
}
