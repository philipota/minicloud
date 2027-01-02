import os
from fastapi import FastAPI
from fastapi.responses import PlainTextResponse

app = FastAPI()

@app.get("/")
def root():
    return {"service": "python-example", "framework": "FastAPI"}

@app.get("/healthz", response_class=PlainTextResponse)
def healthz():
    return "ok"
