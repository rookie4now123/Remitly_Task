# High-Availability Stock Market Simulator

A simplified stock market service built with Go, Gin, PostgreSQL, Docker Compose, and Nginx.

## Overview

The service models:
- `Wallets`: can own quantities of stocks
- `Bank`: the single liquidity provider and source of available stocks
- `Audit log`: records successful wallet buy/sell operations in order

Key rules:
- Stock price is always `1`
- Wallet balance is not tracked
- Buy/sell executes immediately
- No bulk operations are supported
- Initially there are no wallets and the bank is empty

## Architecture

This solution uses:
- `2` Go API instances
- `1` PostgreSQL database
- `1` Nginx load balancer

Why:
- High availability: if one app instance dies, traffic is still served by the other one
- Stateless app layer: all persistent state lives in PostgreSQL
- Chaos support: `POST /chaos` kills only the instance that handled that request

## Endpoints

- `POST /wallets/{wallet_id}/stocks/{stock_name}` with body `{"type":"buy"}` or `{"type":"sell"}`
- `GET /wallets/{wallet_id}`
- `GET /wallets/{wallet_id}/stocks/{stock_name}`
- `GET /stocks`
- `POST /stocks`
- `GET /log`
- `POST /chaos`

## Prerequisites

- Docker
- Docker Compose

## Run

The application is started with one command and accepts the target port as a parameter.

### Windows

```cmd
run.bat 9000
```

### Linux / macOS

```bash
./run.sh 9000
```

After startup, the API is available at:

```text
http://localhost:9000
```

Replace `9000` with any port you passed to the script.

## Stop

From the project directory:

```bash
docker compose down
```

## Example Requests

Set bank state:

```bash
curl -X POST http://localhost:9000/stocks \
  -H "Content-Type: application/json" \
  -d '{"stocks":[{"name":"TSLA","quantity":5},{"name":"AAPL","quantity":3}]}'
```

Buy one share:

```bash
curl -X POST http://localhost:9000/wallets/Alice/stocks/TSLA \
  -H "Content-Type: application/json" \
  -d '{"type":"buy"}'
```

Get wallet state:

```bash
curl http://localhost:9000/wallets/Alice
```

Get audit log:

```bash
curl http://localhost:9000/log
```

## Testing

The test suite uses a dedicated PostgreSQL instance on port `5433`.

Start the test database:

```bash
docker run --name stock-db-test -e POSTGRES_PASSWORD=password -e POSTGRES_DB=stock_market -p 5433:5432 -d postgres:latest

go test -v
```

Note: tests expect a PostgreSQL instance reachable on `localhost:5433`.

## Chaos / HA Check

Trigger chaos:

```bash
curl -X POST http://localhost:9000/chaos
```

Then immediately call another endpoint:

```bash
curl http://localhost:9000/stocks
```

Expected result:
- the request to `/chaos` returns `Dying...`
- the product remains available through the load balancer
- Docker restarts the killed app container automatically

## Design Notes

- `POST /stocks` replaces the full bank state
- Audit log is written only for successful wallet operations
- Trading logic uses SQL transactions and row locking to avoid inconsistent concurrent updates

