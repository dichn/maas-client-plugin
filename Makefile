# Run all tests (Go + Frontend)
test: test-go test-frontend

test-go:
	GOTOOLCHAIN=go1.25.0 go test ./...

test-frontend:
	yarn test

# Image URL to use all building/pushing image targets
REGISTRY ?= ghcr.io
REPOSITORY ?= $(REGISTRY)/dichn/maas-client-plugin
TAG ?= latest

IMG := $(REPOSITORY):$(TAG)
PODMAN_ARGS ?=

compile:
	yarn run build

podman-build:
	podman build $(PODMAN_ARGS) . -t ${IMG} -f Containerfile

podman-push: podman-build
	podman push ${IMG}
