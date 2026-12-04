SHELL := /usr/bin/env bash
.DEFAULT_GOAL := help

# T45: pin the build JDK to the mise Temurin 21 install (same major as CI's
# setup-java java-version "21"). The stable temurin-21 symlink is preferred;
# fall back to the versioned directory if the symlink is absent.
JAVA_HOME_PINNED := $(HOME)/.local/share/mise/installs/java/temurin-21
JAVA_HOME_FALLBACK := $(HOME)/.local/share/mise/installs/java/temurin-21.0.13.1+2.0.LTS
ifneq ($(wildcard $(JAVA_HOME_PINNED)/bin/java),)
export JAVA_HOME := $(JAVA_HOME_PINNED)
else ifneq ($(wildcard $(JAVA_HOME_FALLBACK)/bin/java),)
export JAVA_HOME := $(JAVA_HOME_FALLBACK)
endif
export ANDROID_HOME ?= $(HOME)/Library/Android/sdk

.PHONY: help test check-scripts toolchain-check check-all test-daemon test-web test-android build build-daemon build-web build-android run-daemon audit

help:
	@echo "GazeDrop XR — Available Makefile targets:"
	@echo "  make test            Run script tests+audit, daemon, web, and Android test suites"
	@echo "  make check-scripts   Run scripts/tests unittest discovery and zero-leak audit"
	@echo "  make toolchain-check Verify JDK 21, Go, Node, Python and Android SDK"
	@echo "  make check-all       Run the full CI-parity gate via scripts/run-all-checks.sh"
	@echo "  make test-daemon     Run Go vet + race-enabled tests in daemon/"
	@echo "  make test-web        Run web typecheck, vitest and production build"
	@echo "  make build           Build gazedropd, gazedrop CLI, web dist, and Android debug APK"
	@echo "  make build-daemon    Build daemon/bin/gazedropd and daemon/bin/gazedrop"
	@echo "  make build-web       Build WebSpatial companion UI in web/"
	@echo "  make build-android   Assemble Android APK and verify 16 KB ELF alignment"
	@echo "  make run-daemon      Start local gazedropd on :9499"
	@echo "  make audit           Run zero-leak security & public repo hygiene audit"

test: check-scripts test-daemon test-web test-android

check-scripts:
	python3 -m unittest discover -s scripts/tests
	@python3 scripts/zero-leak-audit.py

toolchain-check:
	bash scripts/check-toolchain.sh

check-all:
	bash scripts/run-all-checks.sh

test-daemon:
	cd daemon && go vet ./... && go test -v -race -count=1 ./...

test-web:
	@if [ -f web/package.json ]; then \
		cd web && npm run typecheck && npm test && npm run build; \
	else \
		echo "web/package.json not present yet; skipping test-web"; \
	fi

test-android:
	@if [ -x android/gradlew ]; then \
		cd android && ./gradlew testDebugUnitTest --no-daemon; \
	else \
		echo "android/gradlew not present yet; skipping test-android"; \
	fi

build: build-daemon build-web build-android

build-daemon:
	mkdir -p daemon/bin
	cd daemon && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/gazedropd ./cmd/gazedropd
	cd daemon && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/gazedrop ./cmd/gazedrop
	@ls -lh daemon/bin/gazedropd daemon/bin/gazedrop

build-web:
	@if [ -f web/package.json ]; then \
		cd web && npm run build; \
	else \
		echo "web/package.json not present yet; skipping build-web"; \
	fi

build-android:
	@if [ -x android/gradlew ]; then \
		(cd android && ./gradlew assembleDebug --no-daemon); \
		ZIPALIGN="$$(find "$(ANDROID_HOME)/build-tools" -name zipalign -type f 2>/dev/null | sort -V | tail -n1)"; \
		if [ -n "$$ZIPALIGN" ] && [ -f android/app/build/outputs/apk/debug/app-debug.apk ]; then \
			"$$ZIPALIGN" -c -P 16 4 android/app/build/outputs/apk/debug/app-debug.apk && \
			echo "16KB zipalign verification passed."; \
		fi; \
	else \
		echo "android/gradlew not present yet; skipping build-android"; \
	fi

run-daemon: build-daemon
	./daemon/bin/gazedropd --listen :9499

audit:
	@python3 scripts/zero-leak-audit.py
