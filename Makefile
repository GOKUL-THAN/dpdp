.PHONY: setup dev down reset test lint migrate-up migrate-down

setup:
	npm ci
	cd apps/backend && go mod download

dev:
	docker compose --env-file .env.development -f deploy/docker/docker-compose.development.yml up --build

down:
	docker compose -f deploy/docker/docker-compose.development.yml down

reset:
	docker compose -f deploy/docker/docker-compose.development.yml down -v

test:
	npm run test
	npm run backend:test

lint:
	npm run lint
	npm run backend:lint

migrate-up:
	docker compose --env-file .env.development -f deploy/docker/docker-compose.development.yml run --rm migrate up

migrate-down:
	docker compose --env-file .env.development -f deploy/docker/docker-compose.development.yml run --rm migrate down 1
