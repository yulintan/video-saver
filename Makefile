IMAGE     ?= registry.gitlab.com/liuzuocai/video-saver
TAG       ?=
CLUSTER   ?=
ENV_FILE  ?= .env

.PHONY: check-context check-tag build push run k8s-secret-yaml k8s-secret k8s-deploy deploy

check-context:
	@test -n "$(CLUSTER)" || { echo 'Set CLUSTER to the target kubectl context.' >&2; exit 1; }

check-tag:
	@test -n "$(TAG)" && test "$(TAG)" != latest || { echo 'Set TAG to a unique release tag (not latest).' >&2; exit 1; }

build: check-tag
	docker build --platform linux/amd64 -t "$(IMAGE):$(TAG)" .

push: check-tag
	docker push "$(IMAGE):$(TAG)"

run: check-tag
	docker run --rm -p 127.0.0.1:8080:8080 --env-file "$(ENV_FILE)" "$(IMAGE):$(TAG)"

k8s-secret-yaml:
	@./scripts/render-k8s-secret "$(ENV_FILE)"

k8s-secret: check-context k8s-secret-yaml
	kubectl --context "$(CLUSTER)" -n video-saver apply --server-side --field-manager=video-saver-secret -f .secrets/video-saver-env.yaml

k8s-deploy: check-context check-tag
	kubectl set image --local -f k8s/deployment.yaml "video-saver=$(IMAGE):$(TAG)" -o yaml \
		| kubectl --context "$(CLUSTER)" -n video-saver apply -f -
	kubectl --context "$(CLUSTER)" -n video-saver rollout status deployment/video-saver --timeout=120s

deploy: check-context check-tag
	$(MAKE) build
	$(MAKE) push
	$(MAKE) k8s-deploy

.PHONY: mcp
mcp:
	go -C mcp build -trimpath -o "$(CURDIR)/bin/video-saver-mcp" .
