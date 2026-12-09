QCC ?= qcc
QNX_VARIANT ?= gcc_ntox86_64
QNX_CFLAGS ?= -std=c11 -D_QNX_SOURCE -Wall -Wextra -Werror -O2
PROBE_DIR := build/qnx/probe
PROBE_SOURCE := target/probe
TARGET_SOURCE := target/conveyor
TARGET_BINARY := build/qnx/faultline-target

.PHONY: probe conveyor check-qcc
probe: $(PROBE_DIR)/ipc-server $(PROBE_DIR)/ipc-client
conveyor: $(TARGET_BINARY)

check-qcc:
	@command -v "$(QCC)" >/dev/null 2>&1 || { \
		printf '%s\n' 'qcc is unavailable. Source the QNX SDP 8.0 qnxsdp-env.sh first.' >&2; exit 1; \
	}

$(PROBE_DIR)/ipc-%: $(PROBE_SOURCE)/%.c $(PROBE_SOURCE)/probe.h | $(PROBE_DIR) check-qcc
	$(QCC) -V$(QNX_VARIANT) $(QNX_CFLAGS) -o $@ $<

$(PROBE_DIR):
	mkdir -p $@

$(TARGET_BINARY): $(TARGET_SOURCE)/agent.c $(TARGET_SOURCE)/events.c $(TARGET_SOURCE)/services.c $(TARGET_SOURCE)/conveyor.h | check-qcc
	mkdir -p $(@D)
	$(QCC) -V$(QNX_VARIANT) $(QNX_CFLAGS) -o $@ $(filter %.c,$^)
