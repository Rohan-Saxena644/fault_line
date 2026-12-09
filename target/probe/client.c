#include "probe.h"

#include <inttypes.h>
#include <limits.h>
#include <sys/neutrino.h>
#include <sys/types.h>

static long parse_id(const char *text, long minimum)
{
    char *end;
    errno = 0;
    long value = strtol(text, &end, 10);
    if (errno != 0 || end == text || *end != '\0' || value < minimum || value > INT_MAX) {
        fprintf(stderr, "Invalid ID: %s\n", text);
        exit(EXIT_FAILURE);
    }
    return value;
}

static int request(int coid)
{
    int32_t input = PROBE_VALUE;
    int32_t reply = 0;
    uint64_t budget_ns = PROBE_BUDGET_MS * NS_PER_MS;
    uint64_t start = monotonic_ms();
    if (TimerTimeout(CLOCK_MONOTONIC, _NTO_TIMEOUT_SEND | _NTO_TIMEOUT_REPLY,
                     NULL, &budget_ns, NULL) == -1) {
        perror("TimerTimeout(SEND|REPLY)");
        return EXIT_FAILURE;
    }
    long status = MsgSend(coid, &input, sizeof(input), &reply, sizeof(reply));
    int send_error = errno;
    uint64_t end = monotonic_ms();
    printf("client request ms=%" PRIu64 " budget_ms=%d value=%" PRId32 "\n",
           start, PROBE_BUDGET_MS, input);
    if (status == -1 && send_error == ETIMEDOUT) {
        printf("client timeout ms=%" PRIu64 " elapsed_ms=%" PRIu64 " error=ETIMEDOUT\n",
               end, end - start);
        return EXIT_SUCCESS;
    }
    if (status == 0 && reply == PROBE_VALUE + 1) {
        printf("client reply ms=%" PRIu64 " elapsed_ms=%" PRIu64 " value=%" PRId32 "\n",
               end, end - start, reply);
        return EXIT_SUCCESS;
    }
    if (status == -1) {
        errno = send_error;
        perror("MsgSend");
    } else {
        fprintf(stderr, "Unexpected reply: status=%ld value=%" PRId32 "\n", status, reply);
    }
    return EXIT_FAILURE;
}

int main(int argc, char **argv)
{
    if (argc != 3) {
        fprintf(stderr, "Usage: %s server-pid channel-id\n", argv[0]);
        return EXIT_FAILURE;
    }
    pid_t pid = (pid_t)parse_id(argv[1], 1);
    int chid = (int)parse_id(argv[2], 0);
    int coid = ConnectAttach(0, pid, chid, _NTO_SIDE_CHANNEL, _NTO_COF_CLOEXEC);
    if (coid == -1) {
        perror("ConnectAttach");
        return EXIT_FAILURE;
    }
    int result = request(coid);
    if (ConnectDetach(coid) == -1) {
        perror("ConnectDetach(client)");
        return EXIT_FAILURE;
    }
    return result;
}
