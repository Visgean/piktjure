.PHONY: build web test
build: web
	go build -buildvcs=false -o piktjure ./cmd/piktjure
web:
	cd web && npm install && npm run build
	touch web/dist/.keep
test:
	go test -buildvcs=false ./...
.PHONY: offline
offline:
	cd web && node node_modules/typescript/bin/tsc --noEmit && node offline.cjs
	go build -buildvcs=false -o piktjure ./cmd/piktjure

.PHONY: dev
dev:
	./piktjure -dev $(ARGS)
