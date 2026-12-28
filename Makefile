IMAGE ?= provider-cnpg:dev

.PHONY: generate test packages
generate:
	python3 hack/generate.py

test:
	go test ./...
	python3 hack/test_render.py

packages:
	mkdir -p _output
	docker build -t $(IMAGE) .
	crossplane xpkg build --package-root=package --embed-runtime-image=$(IMAGE) --package-file=_output/provider-cnpg.xpkg
	crossplane xpkg build --package-root=configuration --package-file=_output/configuration-cnpg.xpkg
