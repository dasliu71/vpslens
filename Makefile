TAGS := netgo osusergo sqlite_omit_load_extension
.PHONY: all ui test build
all: ui test build
ui:
	cd web && npm ci --no-audit --no-fund && npm run build
test:
	go test -tags '$(TAGS)' ./...
	go vet -tags '$(TAGS)' ./...
build:
	CGO_ENABLED=1 go build -buildvcs=false -tags '$(TAGS)' -trimpath -ldflags '-s -w -linkmode external -extldflags "-static -s"' -o vpslens .
.PHONY: demo
demo:
	cd web && ./node_modules/.bin/vite build --mode demo
	python3 scripts/demo.py
