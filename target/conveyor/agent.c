#include "conveyor.h"

#include <errno.h>
#include <fcntl.h>
#include <inttypes.h>
#include <poll.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/utsname.h>
#include <sys/wait.h>
#include <unistd.h>

struct agent {
    struct fl_config config;
    struct fl_context context;
    struct fl_endpoint children[FL_ROLE_COUNT];
    int pipe[2];
    uint32_t sequence;
    uint32_t forward_drops;
    uint32_t recovery_request;
    uint64_t restart_sensor_at;
    bool terminated[FL_ROLE_COUNT];
    bool expected_kill[FL_ROLE_COUNT];
    unsigned reads;
    bool armed;
    bool output_broken;
    char command[16];
    unsigned command_size;
    unsigned char packet[sizeof(struct fl_event)];
    size_t packet_size;
};

static const char *const roles[FL_ROLE_COUNT] = {"supervisor", "sensor", "controller", "actuator"};
static const char *const kinds[FL_KIND_COUNT] = {
    "run_started", "cleanup_started", "run_ended", "process_started", "process_ready", "process_exited",
    "sensor_request", "request_received",
    "sensor_reply", "fault_armed", "fault_applied", "late_reply", "request_timeout", "sensor_unavailable",
    "stale_rejected", "stop_request", "actuator_stop_ack", "actuator_state", "controller_state",
    "ready_to_rearm", "rearm_accepted", "rearm_rejected", "rearmed",
    "receive_paused", "receive_resumed", "sensor_terminated", "controller_terminated", "sensor_connected",
    "stale_sent", "lease_granted", "lease_rejected", "watchdog_expired", "actuator_stopped",
};
static const char *const scenarios[] = {"healthy", "delayed-reply", "delayed-receive", "sensor-termination",
                                        "stale-reading", "controller-termination"};
static const char *const states[] = {"starting", "running", "faulted", "stopped", "recovering", "ready-to-rearm"};
static const char *const cleanup_reasons[] = {"completed", "harness_timeout", "user_stop", "agent_error"};
static volatile sig_atomic_t interrupted;

static void interrupt(int signo)
{
    (void)signo;
    interrupted = 1;
}

static bool forward(struct agent *agent, struct fl_event event)
{
    char detail[256] = "";
    if (event.request) {
        snprintf(detail, sizeof(detail), ",\"request_id\":%" PRIu32, event.request);
    }
    size_t used = strlen(detail);
    switch (event.kind) {
    case FL_RUN_ENDED:
        snprintf(detail, sizeof(detail), ",\"dropped_events\":%" PRIu32, event.value);
        break;
    case FL_CLEANUP_STARTED:
        snprintf(detail, sizeof(detail), ",\"reason\":\"%s\"", cleanup_reasons[event.value]);
        break;
    case FL_CONTROLLER_STATE:
        snprintf(detail, sizeof(detail), ",\"state\":\"%s\"", states[event.value]);
        break;
    case FL_ACTUATOR_STATE:
        snprintf(detail, sizeof(detail), ",\"moving\":%s,\"position_mm\":%" PRIu32,
                 event.moving ? "true" : "false", event.value);
        break;
    case FL_SENSOR_REPLY:
    case FL_STALE_REJECTED:
    case FL_STALE_SENT:
        snprintf(detail + used, sizeof(detail) - used, ",\"position_mm\":%" PRIu32
                 ",\"reading_seq\":%" PRIu32 ",\"reading_generation\":%" PRIu32 ",\"sampled_at_ns\":%" PRIu64,
                 event.value, event.reading_seq, event.reading_generation, event.sampled_at);
        break;
    case FL_SENSOR_CONNECTED:
        snprintf(detail + used, sizeof(detail) - used, ",\"reading_generation\":%" PRIu32, event.reading_generation);
        break;
    case FL_SENSOR_UNAVAILABLE: {
        const char *error = event.value == ESRCH ? "ESRCH" : event.value == EBADF ? "EBADF" :
                            event.value ? "other" : "invalid_reading";
        snprintf(detail + used, sizeof(detail) - used, ",\"ipc_error\":\"%s\"", error);
        break;
    }
    case FL_LEASE_GRANTED:
        snprintf(detail + used, sizeof(detail) - used, ",\"lease_deadline_ns\":%" PRIu64 ",\"reading_seq\":%" PRIu32
                 ",\"reading_generation\":%" PRIu32 ",\"sampled_at_ns\":%" PRIu64,
                 event.lease_deadline, event.reading_seq, event.reading_generation, event.sampled_at);
        break;
    case FL_WATCHDOG_EXPIRED:
        snprintf(detail + used, sizeof(detail) - used, ",\"lease_deadline_ns\":%" PRIu64, event.lease_deadline);
        break;
    case FL_SENSOR_TERMINATED:
    case FL_CONTROLLER_TERMINATED:
        snprintf(detail + used, sizeof(detail) - used, ",\"target_pid\":%ld,\"signal\":%d",
                 (long)event.target_pid, event.signal);
        break;
    case FL_PROCESS_EXITED:
        if (event.signal) {
            snprintf(detail, sizeof(detail), ",\"signal\":%d", event.signal);
        }
        break;
    default:
        break;
    }
    char line[512];
    int size = snprintf(line, sizeof(line), "{\"run_id\":\"%s\",\"seq\":%" PRIu32
                        ",\"mono_ns\":%" PRIu64 ",\"process\":\"%s\",\"pid\":%ld"
                        ",\"generation\":%" PRIu32 ",\"kind\":\"%s\"%s}\n",
                        agent->config.id, ++agent->sequence, event.mono_ns, roles[event.role],
                        (long)event.pid, event.generation, kinds[event.kind], detail);
    if (agent->output_broken || size <= 0 || size >= (int)sizeof(line)) {
        agent->output_broken = true;
        return false;
    }
    ssize_t n;
    do {
        n = write(STDOUT_FILENO, line, (size_t)size);
    } while (n == -1 && errno == EINTR);
    if (n == size) {
        return true;
    }
    if (n == -1 && (errno == EAGAIN || errno == EWOULDBLOCK)) {
        agent->forward_drops++;
    } else {
        agent->output_broken = true;
    }
    return false;
}

static bool supervisor_event(struct agent *agent, enum fl_kind kind, uint32_t value)
{
    return forward(agent, fl_event(&agent->context, kind, 0, value));
}

static void child_event(struct agent *agent, enum fl_role role, enum fl_kind kind, int signo)
{
    struct fl_event event = fl_event(&agent->context, kind, 0, 0);
    event.role = role;
    event.pid = agent->children[role].pid;
    event.generation = agent->children[role].generation;
    event.signal = signo;
    forward(agent, event);
}

static bool sensor_termination(const struct agent *agent)
{
    return agent->config.scenario == FL_SENSOR_EXIT || agent->config.scenario == FL_STALE_READING;
}

static void arm_sensor_fault(struct agent *agent)
{
    if (agent->armed || (agent->config.scenario != FL_DELAY_REPLY && !sensor_termination(agent))) {
        return;
    }
    agent->armed = true;
    supervisor_event(agent, FL_FAULT_ARMED, 0);
    atomic_store_explicit(&agent->context.shared->delay_armed, 1, memory_order_release);
}

static bool terminate_child(struct agent *agent, enum fl_role role, enum fl_kind kind, uint32_t request)
{
    pid_t pid = agent->children[role].pid;
    if (pid <= 0 || agent->terminated[role]) {
        return false;
    }
    struct fl_event event = fl_event(&agent->context, kind, request, 0);
    event.target_pid = pid;
    event.signal = SIGKILL;
    if (kill(pid, SIGKILL) == -1) {
        perror("signal run child");
        return false;
    }
    agent->terminated[role] = true;
    agent->expected_kill[role] = true;
    forward(agent, event);
    return true;
}

static bool drain(struct agent *agent, bool accept_ready)
{
    // Return to poll periodically even under continuous traffic.
    for (unsigned i = 0; !accept_ready || i < 64; ++i) {
        ssize_t n = read(agent->pipe[0], agent->packet + agent->packet_size,
                         sizeof(agent->packet) - agent->packet_size);
        if (n == 0 || (n == -1 && (errno == EAGAIN || errno == EWOULDBLOCK || errno == EINTR))) {
            return true;
        }
        if (n == -1) {
            return false;
        }
        agent->packet_size += (size_t)n;
        if (agent->packet_size != sizeof(agent->packet)) {
            continue;
        }
        struct fl_event event;
        memcpy(&event, agent->packet, sizeof(event));
        agent->packet_size = 0;
        if (event.kind == FL_PROCESS_READY && accept_ready) {
            struct fl_endpoint *child = &agent->children[event.role];
            child->channel = (int)event.value;
            if (event.role == FL_SENSOR && event.pid == child->pid && event.generation == child->generation) {
                struct fl_shared *shared = agent->context.shared;
                shared->sensors[child->generation - 1] = *child;
                atomic_store_explicit(&shared->sensor_generation, child->generation, memory_order_release);
            }
        }
        if (event.kind == FL_STOP_REQUEST) {
            agent->recovery_request = event.request;
        }
        forward(agent, event);
        if (!accept_ready || !agent->config.auto_inject) {
            continue;
        }
        if (event.kind == FL_SENSOR_REPLY && ++agent->reads == FL_FAULT_AFTER_READS) {
            arm_sensor_fault(agent);
        }
        if (event.kind == FL_FAULT_APPLIED && sensor_termination(agent) &&
            !terminate_child(agent, FL_SENSOR, FL_SENSOR_TERMINATED, event.request)) {
            return false;
        }
        if (event.kind == FL_LEASE_GRANTED && agent->config.scenario == FL_CONTROLLER_EXIT &&
            agent->reads >= FL_FAULT_AFTER_READS && !agent->terminated[FL_CONTROLLER] &&
            !terminate_child(agent, FL_CONTROLLER, FL_CONTROLLER_TERMINATED, event.request)) {
            return false;
        }
    }
    return true;
}

static bool alive(struct agent *agent)
{
    bool ok = true;
    for (enum fl_role role = FL_SENSOR; role < FL_ROLE_COUNT; ++role) {
        pid_t pid = agent->children[role].pid;
        if (pid <= 0) {
            continue;
        }
        int status;
        pid_t reaped = waitpid(pid, &status, WNOHANG);
        if (reaped == pid || (reaped == -1 && errno == ECHILD)) {
            int signo = reaped == pid && WIFSIGNALED(status) ? WTERMSIG(status) : 0;
            if (reaped == pid) {
                child_event(agent, role, FL_PROCESS_EXITED, signo);
            }
            agent->children[role].pid = 0;
            bool expected = agent->expected_kill[role] && signo == SIGKILL;
            agent->expected_kill[role] = false;
            if (expected && role == FL_SENSOR) {
                atomic_store_explicit(&agent->context.shared->sensor_generation, 0, memory_order_release);
                agent->restart_sensor_at = fl_now() + 300 * FL_NS_PER_MS;
            }
            ok = ok && expected;
        } else if (reaped == -1 && errno != EINTR) {
            ok = false;
        }
    }
    return ok;
}

static bool spawn_child(struct agent *agent, enum fl_role role)
{
    uint32_t generation = agent->children[role].generation + 1;
    pid_t pid = fork();
    if (pid == 0) {
        signal(SIGTERM, SIG_DFL);
        signal(SIGINT, SIG_DFL);
        signal(SIGHUP, SIG_DFL);
        close(agent->pipe[0]);
        close(STDIN_FILENO);
        close(STDOUT_FILENO);
        struct fl_context context = agent->context;
        context.role = role;
        context.generation = generation;
        int result;
        switch (role) {
        case FL_SENSOR: result = fl_sensor(&context); break;
        case FL_ACTUATOR: result = fl_actuator(&context); break;
        default: result = fl_controller(&context, agent->children[FL_ACTUATOR]); break;
        }
        _exit(result);
    }
    if (pid == -1) {
        perror("fork");
        return false;
    }
    agent->children[role] = (struct fl_endpoint){.pid = pid, .channel = -1, .generation = generation};
    child_event(agent, role, FL_PROCESS_STARTED, 0);
    return true;
}

static bool read_command(struct agent *agent)
{
    char chunk[64];
    ssize_t n = read(STDIN_FILENO, chunk, sizeof(chunk));
    if (n <= 0) {
        return n == -1 && (errno == EINTR || errno == EAGAIN || errno == EWOULDBLOCK);
    }
    for (ssize_t i = 0; i < n; ++i) {
        if (chunk[i] == '\n') {
            if (agent->command_size == 4 && memcmp(agent->command, "stop", 4) == 0) {
                return false;
            }
            if (agent->command_size == 5 && memcmp(agent->command, "delay", 5) == 0) {
                arm_sensor_fault(agent);
            }
            if (agent->command_size == 5 && memcmp(agent->command, "rearm", 5) == 0) {
                unsigned available = FL_REARM_AVAILABLE;
                struct fl_event decision = fl_event(&agent->context, FL_REARM_REJECTED, agent->recovery_request, 0);
                if (decision.request && atomic_compare_exchange_strong(&agent->context.shared->rearm, &available, FL_REARM_REQUESTED)) {
                    decision.kind = FL_REARM_ACCEPTED;
                }
                forward(agent, decision);
            }
            agent->command_size = 0;
        } else if (agent->command_size < sizeof(agent->command)) {
            agent->command[agent->command_size++] = chunk[i];
        }
    }
    return true;
}

static enum fl_cleanup run_children(struct agent *agent, uint64_t limit)
{
    if (!spawn_child(agent, FL_SENSOR) || !spawn_child(agent, FL_ACTUATOR)) {
        return FL_AGENT_ERROR;
    }
    struct pollfd fds[] = {{.fd = STDIN_FILENO, .events = POLLIN}, {.fd = agent->pipe[0], .events = POLLIN}};
    while (!interrupted && fl_now() < limit) {
        if (!alive(agent) || agent->output_broken) {
            return FL_AGENT_ERROR;
        }
        if (agent->restart_sensor_at && fl_now() >= agent->restart_sensor_at) {
            agent->restart_sensor_at = 0;
            if (!spawn_child(agent, FL_SENSOR)) {
                return FL_AGENT_ERROR;
            }
        }
        if (agent->children[FL_CONTROLLER].generation == 0 && agent->children[FL_SENSOR].channel >= 0 &&
            agent->children[FL_ACTUATOR].channel >= 0 && !spawn_child(agent, FL_CONTROLLER)) {
            return FL_AGENT_ERROR;
        }
        int status = poll(fds, 2, 10);
        if (status == -1 && errno != EINTR) {
            return FL_AGENT_ERROR;
        }
        if (status <= 0) {
            continue;
        }
        if (fds[0].revents && !read_command(agent)) {
            return FL_USER_STOP;
        }
        if (fds[1].revents && !drain(agent, true)) {
            return FL_AGENT_ERROR;
        }
    }
    if (interrupted) {
        return FL_USER_STOP;
    }
    if (agent->children[FL_CONTROLLER].generation == 0 ||
        (agent->children[FL_CONTROLLER].pid <= 0 && !agent->terminated[FL_CONTROLLER])) {
        return FL_AGENT_ERROR;
    }
    return agent->config.scenario == FL_HEALTHY ? FL_COMPLETED : FL_HARNESS_TIMEOUT;
}

static bool cleanup_children(struct agent *agent)
{
    const enum fl_role stop_order[] = {FL_CONTROLLER, FL_SENSOR, FL_ACTUATOR};
    for (int pass = 0; pass < 2; ++pass) {
        int signo = pass == 0 ? SIGTERM : SIGKILL;
        for (size_t i = 0; i < sizeof(stop_order) / sizeof(*stop_order); ++i) {
            enum fl_role role = stop_order[i];
            if (agent->children[role].pid > 0) {
                (void)kill(agent->children[role].pid, signo);
            }
        }
        uint64_t limit = fl_now() + 150 * FL_NS_PER_MS;
        do {
            (void)alive(agent);
            bool pending = false;
            for (enum fl_role role = FL_SENSOR; role < FL_ROLE_COUNT; ++role) {
                pending |= agent->children[role].pid > 0;
            }
            if (!pending) {
                return true;
            }
            (void)fl_sleep(5);
        } while (fl_now() < limit);
    }
    return false;
}

static bool set_nonblocking(int fd)
{
    int flags = fcntl(fd, F_GETFL);
    return flags != -1 && fcntl(fd, F_SETFL, flags | O_NONBLOCK) != -1;
}

static int supervise(struct agent *agent)
{
    struct fl_shared *shared = mmap(NULL, sizeof(*shared), PROT_READ | PROT_WRITE,
                                    MAP_SHARED | MAP_ANON, -1, 0);
    if (shared == MAP_FAILED || pipe(agent->pipe) == -1 || !set_nonblocking(agent->pipe[0]) ||
        !set_nonblocking(agent->pipe[1]) || !set_nonblocking(STDOUT_FILENO) || !set_nonblocking(STDIN_FILENO)) {
        perror("agent setup");
        return 1;
    }
    for (enum fl_role role = FL_SUPERVISOR; role < FL_ROLE_COUNT; ++role) {
        atomic_init(&shared->dropped[role], 0);
    }
    atomic_init(&shared->delay_armed, 0);
    atomic_init(&shared->rearm, FL_REARM_UNAVAILABLE);
    atomic_init(&shared->sensor_generation, 0);
    atomic_init(&shared->retired_reading_available, 0);
    agent->context = (struct fl_context){
        .config = &agent->config, .shared = shared, .events = agent->pipe[1], .role = FL_SUPERVISOR, .generation = 1,
    };
    signal(SIGPIPE, SIG_IGN);
    struct sigaction handler = {.sa_handler = interrupt};
    sigemptyset(&handler.sa_mask);
    if (sigaction(SIGTERM, &handler, NULL) == -1 || sigaction(SIGINT, &handler, NULL) == -1 ||
        sigaction(SIGHUP, &handler, NULL) == -1) {
        return 1;
    }
    struct fl_event start = fl_event(&agent->context, FL_RUN_STARTED, 0, 0);
    if (!forward(agent, start)) {
        return 1;
    }
    enum fl_cleanup reason = run_children(agent, start.mono_ns + agent->config.run_limit_ms * FL_NS_PER_MS);
    supervisor_event(agent, FL_CLEANUP_STARTED, reason);
    bool stopped = cleanup_children(agent);
    close(agent->pipe[1]);
    bool drained = drain(agent, false);
    close(agent->pipe[0]);
    uint32_t dropped = agent->forward_drops;
    for (enum fl_role role = FL_SENSOR; role < FL_ROLE_COUNT; ++role) {
        dropped += atomic_load_explicit(&shared->dropped[role], memory_order_relaxed);
    }
    bool ended = stopped && drained && agent->packet_size == 0 && supervisor_event(agent, FL_RUN_ENDED, dropped);
    munmap(shared, sizeof(*shared));
    return ended && reason != FL_AGENT_ERROR ? 0 : 1;
}

static bool number(const char *s, unsigned *value)
{
    if (!*s || strspn(s, "0123456789") != strlen(s)) {
        return false;
    }
    errno = 0;
    unsigned long parsed = strtoul(s, NULL, 10);
    if (errno || parsed > 60000) {
        return false;
    }
    *value = (unsigned)parsed;
    return true;
}

static bool configure_fault(struct fl_config *config, const char *scenario, const char *lease)
{
    size_t index = 0;
    while (index < sizeof(scenarios) / sizeof(*scenarios) && strcmp(scenario, scenarios[index]) != 0) {
        ++index;
    }
    if (index == sizeof(scenarios) / sizeof(*scenarios) || !number(lease, &config->lease_ms)) {
        return false;
    }
    config->scenario = (enum fl_scenario)index;
    bool timed_fault = config->scenario == FL_DELAY_REPLY || config->scenario == FL_DELAY_RECEIVE;
    return timed_fault == (config->sensor_delay_ms != 0) &&
        (config->scenario <= FL_DELAY_REPLY || (config->auto_inject && config->sensor_timeout_ms)) &&
        (config->scenario != FL_CONTROLLER_EXIT || config->lease_ms) &&
        (!config->lease_ms || (config->sensor_timeout_ms && config->lease_ms >= 200 &&
                              config->lease_ms <= 5000 && config->lease_ms < config->run_limit_ms));
}

int main(int argc, char **argv)
{
    if (argc == 2 && strcmp(argv[1], "identify") == 0) {
        struct utsname name;
        if (uname(&name) == -1 || strcmp(name.sysname, "QNX") != 0 ||
            strspn(name.release, "0123456789.") != strlen(name.release)) {
            return 1;
        }
#if defined(__x86_64__)
        printf("{\"os\":\"QNX\",\"release\":\"%s\",\"arch\":\"x86_64\"}\n", name.release);
        return 0;
#else
        return 1;
#endif
    }
    struct agent agent = {0};
    struct fl_config *config = &agent.config;
    if ((argc != 7 && argc != 9) || strcmp(argv[1], "run") != 0 || !*argv[2] || strlen(argv[2]) > FL_RUN_ID_MAX ||
        strspn(argv[2], "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz-_") != strlen(argv[2]) ||
        !number(argv[3], &config->sensor_timeout_ms) || !number(argv[4], &config->sensor_delay_ms) ||
        !number(argv[5], &config->run_limit_ms) || config->run_limit_ms == 0 ||
        config->sensor_timeout_ms >= config->run_limit_ms ||
        (strcmp(argv[6], "auto") != 0 && strcmp(argv[6], "manual") != 0)) {
        fprintf(stderr, "Usage: %s identify | run ID TIMEOUT_MS DELAY_MS LIMIT_MS auto|manual [SCENARIO LEASE_MS]\n", argv[0]);
        return 2;
    }
    strcpy(config->id, argv[2]);
    config->auto_inject = strcmp(argv[6], "auto") == 0;
    if (!configure_fault(config, argc == 9 ? argv[7] : (config->sensor_delay_ms ? "delayed-reply" : "healthy"),
                         argc == 9 ? argv[8] : "0")) {
        fprintf(stderr, "Invalid scenario, delay, or lease\n");
        return 2;
    }
    return supervise(&agent);
}
