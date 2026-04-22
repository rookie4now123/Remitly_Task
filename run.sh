#!/bin/bash
if [ -z "$1" ]; then
  echo "Usage: ./run.sh <PORT>"
  exit 1
fi

export APP_PORT=$1
echo "Starting Stock Market on port $APP_PORT..."
docker-compose up --build -d