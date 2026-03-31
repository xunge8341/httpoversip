# round30 delivery

## Fixed in code
- Shrink `RequestTransferOpen` control metadata so the open packet stays below the strict secure-boundary MTU budget.
- Accept RTP advert without requiring redundant `X-HOS-Transfer-Delivery-Family` on the open request.
- Preflight local transfer-control schema and budget before returning the streaming HTTP response.
- Stop logging `forward_succeeded` for `rtp_stream` before the body has actually streamed.
- Add a budget regression test for `RequestTransferOpen`.
