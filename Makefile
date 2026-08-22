.PHONY: build test demo-local-thread-refresh demo-local-thread-check

MAILSPLICE_BIN ?= /tmp/mailsplice
FIXTURES_CONFIG ?= examples/config/fixtures-dir.yaml
FIXTURES_ACCOUNT ?= fixtures
FIXTURES_INDEX ?= /tmp/mailsplice-fixtures-index.json
LOCAL_THREAD_DEMO_DIR ?= examples/artifacts/local-thread-demo

build:
	go build -o $(MAILSPLICE_BIN) ./cmd/mailsplice

test:
	go test ./...

demo-local-thread-refresh: build
	go run ./examples/go/refresh_local_thread_demo \
		--mailsplice-bin $(MAILSPLICE_BIN) \
		--config $(FIXTURES_CONFIG) \
		--account $(FIXTURES_ACCOUNT) \
		--index $(FIXTURES_INDEX) \
		--output-dir $(LOCAL_THREAD_DEMO_DIR)

demo-local-thread-check: build
	go run ./examples/go/refresh_local_thread_demo \
		--mailsplice-bin $(MAILSPLICE_BIN) \
		--config $(FIXTURES_CONFIG) \
		--account $(FIXTURES_ACCOUNT) \
		--index $(FIXTURES_INDEX) \
		--output-dir $(LOCAL_THREAD_DEMO_DIR) \
		--check
