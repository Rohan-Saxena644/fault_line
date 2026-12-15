QCC ?= qcc
QNX_VARIANT ?= gcc_ntox86_64
QNX_CFLAGS ?= -std=c11 -D_QNX_SOURCE -Wall -Wextra -Werror -O2
PROBE_DIR := build/qnx/probe
PROBE_SOURCE := target/probe
TARGET_SOURCE := target/conveyor
TARGET_BINARY := build/qnx/faultline-target

.PHONY: probe conveyor check-qcc test-lease workbench lab
probe: $(PROBE_DIR)/ipc-server $(PROBE_DIR)/ipc-client
conveyor: $(TARGET_BINARY)

workbench:
	cd web && npm run build
	mkdir -p build
	cd host && go build -tags workbench_ui -o ../build/faultline-workbench ./cmd/faultline

test-lease: build/test-lease
	./build/test-lease

build/test-lease: tests/lease_test.c $(TARGET_SOURCE)/lease.c $(TARGET_SOURCE)/lease.h
	mkdir -p $(@D)
	$(CC) -std=c11 -Wall -Wextra -Werror -I$(TARGET_SOURCE) -o $@ $(filter %.c,$^)

check-qcc:
	@command -v "$(QCC)" >/dev/null 2>&1 || { \
		printf '%s\n' 'qcc is unavailable. Source the QNX SDP 8.0 qnxsdp-env.sh first.' >&2; exit 1; \
	}

$(PROBE_DIR)/ipc-%: $(PROBE_SOURCE)/%.c $(PROBE_SOURCE)/probe.h | $(PROBE_DIR) check-qcc
	$(QCC) -V$(QNX_VARIANT) $(QNX_CFLAGS) -o $@ $<

$(PROBE_DIR):
	mkdir -p $@

$(TARGET_BINARY): $(TARGET_SOURCE)/agent.c $(TARGET_SOURCE)/events.c $(TARGET_SOURCE)/services.c $(TARGET_SOURCE)/conveyor.h $(TARGET_SOURCE)/lease.c $(TARGET_SOURCE)/lease.h | check-qcc
	mkdir -p $(@D)
	$(QCC) -V$(QNX_VARIANT) $(QNX_CFLAGS) -o $@ $(filter %.c,$^)

lab:
	mkdir -p build
	cd host && go build -o ../build/faultline ./cmd/faultline
	cd web && npm run check && node lab.mjs
