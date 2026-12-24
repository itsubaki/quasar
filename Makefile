SHELL := /bin/bash

PROJECT_ID := $(shell gcloud config get-value project)
DATABASE_ID := $(shell gcloud config get-value project)
TARGET_URL = $(shell gcloud run services describe quasar --region asia-northeast1 --format 'value(status.url)' --project ${PROJECT_ID})
SERVICE_NAME := quasar
LOCATION := asia-northeast1
IMAGE := ${LOCATION}-docker.pkg.dev/${PROJECT_ID}/${SERVICE_NAME}/app
TAG := latest
MAX_CONCURRENT ?= 1
IMAGE_PATH := $(firstword $(subst :, ,$(IMAGE)))
KEEP_COUNT := 3

update:
	GOPROXY=direct go get github.com/itsubaki/qasm@HEAD
	go get -u
	go mod tidy
	pinact run -u

install:
	go install github.com/bufbuild/buf/cmd/buf@latest
	go install github.com/fullstorydev/grpcurl/cmd/grpcurl@latest
	go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
	go install connectrpc.com/connect/cmd/protoc-gen-connect-go@latest

.PHONY: gen
gen:
	rm -rf gen
	buf lint
	buf generate

test:
	PROJECT_ID=${PROJECT_ID} DATABASE_ID=${DATABASE_ID} go test -v -coverprofile=coverage.txt -covermode=atomic -coverpkg=./...
	grep -Ev "gen|main.go" coverage.txt > tmp.txt
	mv tmp.txt coverage.txt

testwip:
	PROJECT_ID=${PROJECT_ID} DATABASE_ID=${DATABASE_ID} go test -v -godog.tags=wip -coverprofile=coverage.txt -covermode=atomic -coverpkg=./...

testpkg:
	PROJECT_ID=${PROJECT_ID} DATABASE_ID=${DATABASE_ID} go test -v -cover $(shell go list ./... | grep -v /gen/ | grep -v /cmd/ | grep -v -E "quasar$$") -coverprofile=coverage-pkg.txt -covermode=atomic

coverage:
	tail -n +1 coverage.txt     | grep -v 'main' >  cover.txt
	tail -n +2 coverage-pkg.txt | grep -v 'main' >> cover.txt
	go tool cover -html=cover.txt -o cover.html

lint:
	golangci-lint run

artifact:
	gcloud artifacts repositories create ${SERVICE_NAME} --repository-format=docker --location=${LOCATION} --project=${PROJECT_ID}

.PHONY: schema
schema:
	bq --project_id="${PROJECT_ID}" --location="${LOCATION}" query --use_legacy_sql=false 'CREATE SCHEMA IF NOT EXISTS ${SERVICE_NAME} OPTIONS(location = "${LOCATION}");'
	bq --project_id="${PROJECT_ID}" --location="${LOCATION}" query --use_legacy_sql=false < execlog/schema.sql

cloudbuild:
	gcloud builds submit --config cloudbuild.yaml --substitutions=_IMAGE=${IMAGE},_TAG=${TAG} .

build:
	gcloud auth configure-docker ${LOCATION}-docker.pkg.dev --quiet
	gcloud artifacts repositories list
	docker build --pull --no-cache --platform linux/amd64 -t ${IMAGE} .
	docker push ${IMAGE}

deploy:
	gcloud artifacts docker images describe ${IMAGE}
	gcloud run deploy --region ${LOCATION} --project ${PROJECT_ID} --image ${IMAGE} --set-env-vars=PROJECT_ID=${PROJECT_ID},DATABASE_ID=${DATABASE_ID},USE_CPROF=true,MAX_QUBITS=12,MAX_CONCURRENT=${MAX_CONCURRENT} ${SERVICE_NAME}
	gcloud run services update-traffic ${SERVICE_NAME} --to-latest --region ${LOCATION} --project ${PROJECT_ID}

cleanup:
	gcloud run revisions list --service $(SERVICE_NAME) --region $(LOCATION) --project $(PROJECT_ID) --sort-by='~metadata.creationTimestamp' --format='value(metadata.name)' | tail -n +$(shell expr $(KEEP_COUNT) + 1) | xargs -r -I {} gcloud run revisions delete {} --region $(LOCATION) --project $(PROJECT_ID) --quiet
	gcloud artifacts docker images list $(IMAGE_PATH) --project $(PROJECT_ID) --sort-by='~create_time' --format='value(version)' | tail -n +$(shell expr $(KEEP_COUNT) + 1) | xargs -r -I {} gcloud artifacts docker images delete $(IMAGE_PATH)@{} --project $(PROJECT_ID) --delete-tags --quiet

package:
	@echo ${PAT} | docker login ghcr.io -u itsubaki --password-stdin
	docker tag ${IMAGE} ghcr.io/itsubaki/${SERVICE_NAME}
	docker push ghcr.io/itsubaki/${SERVICE_NAME}

up:
	echo "PROJECT_ID: ${PROJECT_ID}"
	echo "GOOGLE_APPLICATION_CREDENTIALS: ${GOOGLE_APPLICATION_CREDENTIALS}"
	docker compose up

run:
	PROJECT_ID=${PROJECT_ID} DATABASE_ID=${DATABASE_ID} USE_PPROF=true go run main.go

bell:
	@curl -s \
		-H "Authorization: Bearer $(shell gcloud auth print-identity-token)" \
		-H "Content-Type: application/json" \
		-d "$$(jq -Rs '{code: .}' testdata/bell.qasm)" \
		$(shell gcloud run services describe ${SERVICE_NAME} --project ${PROJECT_ID} --format 'value(status.url)')/quasar.v1.QuasarService/Simulate | jq .

qft:
	@curl -s \
		-H "Authorization: Bearer $(shell gcloud auth print-identity-token)" \
		-H "Content-Type: application/json" \
		-d "$$(jq -Rs '{code: .}' testdata/qft.qasm)" \
		$(shell gcloud run services describe ${SERVICE_NAME} --project ${PROJECT_ID} --format 'value(status.url)')/quasar.v1.QuasarService/Simulate | jq .

curl:
	@curl -s \
		-H 'Content-Type: application/json' \
		-d "$$(jq -Rs '{code: .}' testdata/bell.qasm)" \
		localhost:8080/quasar.v1.QuasarService/Simulate | jq .

share:
	@curl -s \
		-H 'Content-Type: application/json' \
		-d "$$(jq -Rs '{code: .}' testdata/bell.qasm)" \
		localhost:8080/quasar.v1.QuasarService/Share | jq .

edit:
	@curl -s \
		-H 'Content-Type: application/json' \
		-d '{"id": "64EsAqoWwdHeRn3o"}' \
		localhost:8080/quasar.v1.QuasarService/Edit | jq .

validate:
	@curl -s \
		-H 'Content-Type: application/json' \
		-d "$$(jq -Rs '{code: .}' testdata/bell.qasm)" \
		localhost:8080/quasar.v1.QuasarService/Validate | jq .

installclisrc:
	go install ./cli/quasar

installcli:
	go install github.com/itsubaki/quasar/cli/quasar@latest

# export PROJECT_ID=$(gcloud config get-value project)
# export TARGET_URL="$(gcloud run services describe quasar --project ${PROJECT_ID} --format 'value(status.url)')"
# export IDENTITY_TOKEN="$(gcloud auth print-identity-token)"
.PHONY: cli
cli:
	@IDENTITY_TOKEN=$(shell gcloud auth print-identity-token) TARGET_URL=${TARGET_URL} quasar validate -f  testdata/bell.qasm | jq .
	@IDENTITY_TOKEN=$(shell gcloud auth print-identity-token) TARGET_URL=${TARGET_URL} quasar simulate -f  testdata/bell.qasm | jq .
	@IDENTITY_TOKEN=$(shell gcloud auth print-identity-token) TARGET_URL=${TARGET_URL} quasar share    -f  testdata/bell.qasm | jq .
	@IDENTITY_TOKEN=$(shell gcloud auth print-identity-token) TARGET_URL=${TARGET_URL} quasar edit     -id NbBucN9CiuSEIHHP   | jq .

inspector:
	npx @modelcontextprotocol/inspector --transport http --server-url http://localhost:8080/mcp
