SHELL := /usr/bin/env bash
.DEFAULT_GOAL := help

JAVA_HOME_DEFAULT := $(HOME)/.local/share/mise/installs/java/temurin-21.0.13.1+2.0.LTS
ifneq ($(wildcard $(JAVA_HOME_DEFAULT)),)
export JAVA_HOME := $(JAVA_HOME_DEFAULT)
endif
export ANDROID_HOME ?= $(HOME)/Library/Android/sdk

.PHONY: help test test-daemon test-web test-android build build-daemon build-web build-android run-daemon audit

help:
	@echo "GazeDrop XR — Available Makefile targets:"
	@echo "  make test            Run daemon, web, and Android test suites"
	@echo "  make test-daemon     Run Go vet + race-enabled tests in daemon/"
	@echo "  make build           Build gazedropd, gazedrop CLI, web dist, and Android debug APK"
	@echo "  make build-daemon    Build daemon/bin/gazedropd and daemon/bin/gazedrop"
	@echo "  make build-web       Build WebSpatial companion UI in web/"
	@echo "  make build-android   Assemble Android APK and verify 16 KB ELF alignment"
	@echo "  make run-daemon      Start local gazedropd on :9499"
	@echo "  make audit           Run zero-leak security & public repo hygiene audit"

test: test-daemon test-web test-android

test-daemon:
	cd daemon && go vet ./... && go test -v -race -count=1 ./...

test-web:
	@if [ -f web/package.json ]; then \
		cd web && npm run build; \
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
