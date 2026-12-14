# Instrument a request and reply

The smallest integration point is the sensor inside the included example. Use the existing supervisor, controller, actuator, and wire format. Replace the synthetic reading calculation with a call into your service. This example assumes a service that produces a position from 0 to 1,999 mm and an obstruction flag.

## Map one service sample

Add this adapter beside `fl_sensor` in `target/conveyor/services.c`. It uses the process generation assigned by the supervisor. Supply the acquisition timestamp with the sample so a cached sample retains its age.

```c
struct position_sample {
    uint32_t mm;
    bool blocked;
    uint32_t sequence;
    uint64_t sampled_at_ns;
};

static struct fl_reading adapt_position(const struct fl_context *ctx,
                                        uint32_t request_id,
                                        struct position_sample sample)
{
    return (struct fl_reading){
        .request_id = request_id,
        .position_mm = sample.mm,
        .obstructed = sample.blocked,
        .sample = {
            .sequence = sample.sequence,
            .generation = ctx->generation,
            .sampled_at = sample.sampled_at_ns,
        },
    };
}
```

In the sensor loop, keep `FL_REQUEST_RECEIVED` immediately after request validation. Replace the `struct fl_reading reading = …` initializer with the following call. Here `read_position` is your service's bounded sample function. Return a positive increasing sequence per generation, using `fl_now()` when the sample is acquired. If your service can fail, handle its failure before constructing a reply.

```c
struct position_sample sample = read_position();
struct fl_reading reading = adapt_position(ctx, request.id, sample);
```

Keep the existing fault trigger, stale-reading substitution and reply path. The obsolete-reading test deliberately preserves the original sample's sequence, generation, and time while assigning the new request ID.

## Follow the event path

1. The controller emits `FL_SENSOR_REQUEST` before the timed call. Keep the timeout setup adjacent to `MsgSend` in `send_request`.
2. The sensor emits `FL_REQUEST_RECEIVED` and, when armed, `FL_FAULT_APPLIED` before the deliberate delay. The same request ID connects them.
3. The controller emits the result it observed. For example, the successful path calls `fl_publish(ctx, reading_event(ctx, FL_SENSOR_REPLY, reading))`. If the call times out, the controller emits `FL_REQUEST_TIMEOUT` and initiates its independent stop path.
4. `target/conveyor/events.c` supplies process identity, generation, and monotonic timestamp. The supervisor in `agent.c` assigns the run ID and sequence number, then writes NDJSON on stdout. Reserve stderr for diagnostics. A dropped pipe write contributes to the final drop count.
5. The evidence analyzer uses matching request IDs to calculate durations and requires actuator motion samples independently of the stop acknowledgment. See the [wire fields and assertions](evidence-format.md).

The snippet is an integration example. Native compilation and execution require SDP 8.0 and a configured guest. Start with the [probe and deployment instructions](qnx-probe.md), then run the [delayed-reply campaign](campaigns.md). To reanalyze a stored run, set `run_dir` to its individual directory and run the command below from the repository root.

```sh
./build/faultline report -manifest "$run_dir/manifest.json" -events "$run_dir/events.ndjson"
```

Keep the original report for transport errors that occurred outside the event stream. Mark all development fixtures with `source: "fixture"`. The host test `TestWorkbenchFixtureRoundTrip` checks the bundled synthetic report against the offline analyzer.
