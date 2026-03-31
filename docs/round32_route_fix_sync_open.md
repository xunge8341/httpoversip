# round32 route fix

- sync RequestTransferOpen before returning stream
- keep exec context alive until body closes
- accept plain 2xx open ack as RTP open success
