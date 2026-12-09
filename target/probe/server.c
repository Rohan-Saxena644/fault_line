#include "probe.h"

#include <inttypes.h>
#include <string.h>
#include <sys/neutrino.h>
#include <unistd.h>

static int delay(void)
{
    struct timespec remaining = {
        .tv_sec = PROBE_DELAY_MS / 1000,
        .tv_nsec = (PROBE_DELAY_MS % 1000) * (long)NS_PER_MS,
    };
    while (nanosleep(&remaining, &remaining) == -1) {
        if (errno != EINTR) {
            perror("nanosleep");
            return -1;
        }
    }
    return 0;
}

static int serve(int chid, int delay_receive, int delay_reply)
{
    if (delay_receive && delay() == -1) {
        return EXIT_FAILURE;
    }

    uint64_t now = monotonic_ms();
    printf("server receive_begin ms=%" PRIu64 "\n", now);
    uint64_t deadline_ns = (now + UINT64_C(3000)) * NS_PER_MS;
    for (;;) {
        union {
            struct _pulse pulse;
            int32_t value;
        } message;
        struct _msg_info info;
        if (TimerTimeout(CLOCK_MONOTONIC, _NTO_TIMEOUT_RECEIVE | TIMER_ABSTIME,
                         NULL, &deadline_ns, NULL) == -1) {
            perror("TimerTimeout(RECEIVE)");
            return EXIT_FAILURE;
        }
        rcvid_t rcvid = MsgReceive(chid, &message, sizeof(message), &info);
        if (rcvid == -1) {
            if (errno == EINTR) {
                continue;
            }
            if (errno == ETIMEDOUT && delay_receive) {
                printf("server queue_empty ms=%" PRIu64 "\n", monotonic_ms());
                return EXIT_SUCCESS;
            }
            perror("MsgReceive");
            return EXIT_FAILURE;
        }
        if (rcvid == 0) {
            if (message.pulse.code == _PULSE_CODE_DISCONNECT) {
                if (ConnectDetach(message.pulse.scoid) == -1) {
                    perror("ConnectDetach(server)");
                    return EXIT_FAILURE;
                }
                printf("server disconnect ms=%" PRIu64 "\n", monotonic_ms());
            }
            continue;
        }

        printf("server received ms=%" PRIu64 "\n", monotonic_ms());
        if (info.srcmsglen != (int)sizeof(message.value) ||
            info.dstmsglen != (int)sizeof(message.value) || message.value != PROBE_VALUE) {
            if (MsgError(rcvid, EINVAL) == -1) {
                perror("MsgError");
            }
            return EXIT_FAILURE;
        }
        if (delay_reply && delay() == -1) {
            return EXIT_FAILURE;
        }
        int32_t reply = message.value + 1;
        if (MsgReply(rcvid, 0, &reply, sizeof(reply)) == -1) {
            if (errno == ESRCH && delay_reply) {
                printf("server late_reply ms=%" PRIu64 " error=ESRCH\n", monotonic_ms());
                return EXIT_SUCCESS;
            }
            perror("MsgReply");
            return EXIT_FAILURE;
        }
        printf("server replied ms=%" PRIu64 " value=%" PRId32 "\n", monotonic_ms(), reply);
        return EXIT_SUCCESS;
    }
}

int main(int argc, char **argv)
{
    if (argc != 2 || (strcmp(argv[1], "healthy") != 0 && strcmp(argv[1], "send") != 0 &&
                      strcmp(argv[1], "reply") != 0)) {
        fprintf(stderr, "Usage: %s healthy|send|reply\n", argv[0]);
        return EXIT_FAILURE;
    }
    setvbuf(stdout, NULL, _IOLBF, 0);
    int chid = ChannelCreate(_NTO_CHF_DISCONNECT);
    if (chid == -1) {
        perror("ChannelCreate");
        return EXIT_FAILURE;
    }
    printf("server ready ms=%" PRIu64 " pid=%ld chid=%d mode=%s\n",
           monotonic_ms(), (long)getpid(), chid, argv[1]);
    int result = serve(chid, strcmp(argv[1], "send") == 0, strcmp(argv[1], "reply") == 0);
    if (ChannelDestroy(chid) == -1) {
        perror("ChannelDestroy");
        return EXIT_FAILURE;
    }
    return result;
}
