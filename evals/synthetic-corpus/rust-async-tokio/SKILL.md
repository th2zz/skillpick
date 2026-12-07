---
name: rust-async-tokio
description: Design async Rust services with Tokio, Send/Sync bounds, Pin, and structured cancellation.
keywords: [rust, tokio, async, futures]
---

# rust-async-tokio

## Guidance

Avoid holding std::sync::Mutex guards across await points.
