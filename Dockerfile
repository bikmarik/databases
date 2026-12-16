FROM node:24-alpine AS frontend
WORKDIR /src
COPY package.json package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY tsconfig.json ./
COPY web/ web/
RUN npm run build

FROM golang:1.26-alpine AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY main.go postgres.go samples.go ./
COPY db/schema.sql db/demo.sql db/snapshot.sql db/
COPY db/samples/ db/samples/
COPY --from=frontend /src/web/ web/
RUN CGO_ENABLED=0 go build -trimpath -o /lendingdesk .

FROM scratch AS app
COPY --from=backend /lendingdesk /lendingdesk
USER 65532:65532
ENV LENDING_CONTAINER=1
ENTRYPOINT ["/lendingdesk"]
