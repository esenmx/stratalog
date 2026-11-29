.PHONY: check lint test e2e demo

check: lint test e2e

lint:
	golangci-lint run ./...

test:
	go test -race -count=1 ./...

e2e:
	bash e2e.sh

# Open a capture covering every TUI case (badges, levels, depth stepping,
# errors, tall rows, paging) in the local build: no app needed.
demo:
	go run ./demo | go run . -
