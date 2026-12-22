# canopenrest

`canopenrest` exposes a REST API for CANopen nodes. By default, it connects to
the Linux SocketCAN interface `can0`.

## Native simulator UDP-CAN

The service can use the native_sim UDP-CAN gateway instead of SocketCAN:

```sh
CAN_TRANSPORT=udp \
CAN_UDP_HOST=192.0.2.10 \
CAN_UDP_PORT=46100 \
go run ./cmd
```

`CAN_UDP_HOST` and `CAN_UDP_PORT` address the UDP-CAN gateway. Optionally set
`CAN_UDP_LISTEN` to choose the local UDP address; otherwise the OS selects an
ephemeral port. The transport uses the 72-byte little-endian frame format from
`zephyr-native-linux-udp-can` (CAN ID, DLC, flags, reserved bytes, and 64 data
bytes). The gateway must forward each request to the simulator and return its
response to the originating UDP endpoint for SDO operations to complete.

The transport is classic CAN only (DLC up to eight bytes). UDP does not
guarantee delivery, ordering, or retransmission; CANopen SDO timeouts still
apply.


## LSS commissioning (Home Assistant / REST)

LSS endpoints are grouped under the `LSS` tag in Swagger:

- `GET /canopenrest/api/v1/lss/node` discovers one waiting node and returns its identity.
- `GET /canopenrest/api/v1/lss/nodes` auto-enumerates all waiting nodes with repeated Fastscan and returns a JSON array of identities.
- `POST /canopenrest/api/v1/lss/node/{uniqueNodeId}` targets a matching identity from either GET endpoint and accepts `{"nodeId":12,"baudRate":125000}`. The path key is `vendorId-productCode-revision-serialNumber`, with eight-digit hexadecimal fields.

Supported baud rates are 1,000,000, 800,000, 500,000, 250,000, 125,000, 50,000, 20,000, and 10,000 bit/s.

Example:

```sh
curl http://localhost:8080/canopenrest/api/v1/lss/nodes
curl -X POST http://localhost:8080/canopenrest/api/v1/lss/node/00000001-00000002-00000001-00001234 \
  -H 'Content-Type: application/json' \
  -d '{"nodeId":12,"baudRate":125000}'
```

Changing CAN bit timing is supported only when the LSS slave implements the
CiA 305 bit-timing services. The CAN gateway/interface must also be switched to
the selected baud rate after activation; this API does not reconfigure the
SocketCAN interface or UDP gateway itself.
