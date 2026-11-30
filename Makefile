COMPOSE := docker compose

.PHONY: env keys dev dev-watch stop down reset-db migrate migrate-down psql test test-integration lint vuln sqlc oapi logs build k6

env:
	@$(COMPOSE) --profile tools run --rm tools "if [ ! -f /work/.env ]; then cp /work/.env.example /work/.env; fi"

keys:
	@$(COMPOSE) --profile tools run --rm tools "umask 077 && mkdir -p /work/secrets && openssl genpkey -algorithm ED25519 -out /work/secrets/jwt_private.pem && openssl pkey -in /work/secrets/jwt_private.pem -pubout -out /work/secrets/jwt_public.pem && head -c 32 /dev/urandom | base64 | tr -d '\n' > /work/secrets/data_encryption_key.b64"

dev:
	$(COMPOSE) up --build postgres migrate api worker admin-web

dev-watch:
	$(COMPOSE) up --build --watch postgres migrate api worker admin-web

stop:
	$(COMPOSE) stop

down:
	$(COMPOSE) down --remove-orphans

reset-db:
	$(COMPOSE) down -v --remove-orphans

migrate:
	$(COMPOSE) run --rm migrate up

migrate-down:
	$(COMPOSE) run --rm migrate down

psql:
	$(COMPOSE) exec postgres psql -U sheto -d sheto

test:
	@$(MAKE) env
	$(COMPOSE) --profile tools run --rm test

test-integration:
	@$(MAKE) env
	$(COMPOSE) --profile tools run --rm test go test -tags=integration ./...

lint:
	$(COMPOSE) --profile tools run --rm lint

vuln:
	@$(MAKE) env
	$(COMPOSE) --profile tools run --rm vuln

sqlc:
	docker run --rm -v .:/src -w /src sqlc/sqlc:latest generate

oapi:
	docker run --rm -v .:/src -w /src ghcr.io/oapi-codegen/oapi-codegen/v2:latest -generate types,gin-server -package api -o api/generated.gen.go api/openapi.yaml

logs:
	$(COMPOSE) logs -f api worker

k6:
	$(COMPOSE) --profile tools run --rm k6 run smoke.js

build:
	$(COMPOSE) build api worker migrate admin-web
