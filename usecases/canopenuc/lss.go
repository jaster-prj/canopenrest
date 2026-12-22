package canopenuc

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"github.com/jaster-prj/canopenrest/entities"
	"github.com/jaster-prj/go-can"
)

const (
	lssMasterID = 0x7e5
	lssSlaveID  = 0x7e4
	lssTimeout  = 40 * time.Millisecond
)

// lssExchange sends an LSS command and waits for its response. A timeout is a
// normal negative result during Fastscan.
func (c *CanOpenUC) lssExchange(request []byte, response byte) (*can.Frame, error) {
	frames := c.network.AcquireFramesChan(nil)
	defer c.network.ReleaseFramesChan(frames.ID)
	if err := c.network.Send(lssMasterID, request); err != nil {
		return nil, err
	}
	timer := time.NewTimer(lssTimeout)
	defer timer.Stop()
	for {
		select {
		case frame, ok := <-frames.C:
			if !ok {
				return nil, errors.New("CAN network stopped during LSS exchange")
			}
			if frame.ArbitrationID == lssSlaveID && frame.DLC > 0 && frame.Data[0] == response {
				return frame, nil
			}
		case <-timer.C:
			return nil, nil
		}
	}
}

// fastscanOneLocked discovers one waiting, unconfigured device and leaves it
// in LSS configuration state. The caller must hold c.mu.
func (c *CanOpenUC) fastscanOneLocked() (entities.LSSIdentity, bool, error) {
	// Reset the fastscan position of all slaves still in waiting state. Slaves
	// already selected by earlier Fastscan passes are in configuration state
	// and ignore this command, allowing enumeration to continue.
	if err := c.network.Send(lssMasterID, []byte{0x51, 0, 0, 0, 0, 0x80, 0, 0}); err != nil {
		return entities.LSSIdentity{}, false, err
	}
	time.Sleep(10 * time.Millisecond)

	identity := entities.LSSIdentity{}
	words := []*uint32{&identity.VendorID, &identity.ProductCode, &identity.Revision, &identity.SerialNumber}
	for field, word := range words {
		for bit := 31; bit >= 0; bit-- {
			candidate := *word | uint32(1)<<uint(bit)
			next := byte(field)
			if bit == 0 {
				next = byte(field + 1)
				if field == 3 {
					next = 0
				}
			}
			request := make([]byte, 8)
			request[0] = 0x51
			binary.LittleEndian.PutUint32(request[1:5], candidate)
			request[5], request[6], request[7] = byte(bit), byte(field), next
			frame, err := c.lssExchange(request, 0x4f)
			if err != nil {
				return entities.LSSIdentity{}, false, err
			}
			if frame != nil {
				*word = candidate
			}
		}
	}
	if identity.VendorID == 0 || identity.SerialNumber == 0 {
		return entities.LSSIdentity{}, false, nil
	}
	identity.UniqueNodeID = lssUniqueNodeID(identity)
	return identity, true, nil
}

func lssUniqueNodeID(identity entities.LSSIdentity) string {
	return fmt.Sprintf("%08X-%08X-%08X-%08X", identity.VendorID, identity.ProductCode, identity.Revision, identity.SerialNumber)
}

// ListUnconfiguredNodes returns the next discovered node as a one-item list.
// The result is held selected until ConfigureUnconfiguredNode is called.
func (c *CanOpenUC) ListUnconfiguredNodes() ([]entities.LSSIdentity, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lssInventoryReady {
		return append([]entities.LSSIdentity(nil), c.lssInventory...), nil
	}
	if c.lssSelected {
		return []entities.LSSIdentity{c.lssIdentity}, nil
	}
	identity, found, err := c.fastscanOneLocked()
	if err != nil || !found {
		return []entities.LSSIdentity{}, err
	}
	c.lssIdentity, c.lssSelected = identity, true
	return []entities.LSSIdentity{identity}, nil
}

// ListAllUnconfiguredNodes auto-enumerates waiting slaves with repeated
// Fastscan passes. Each match is held in configuration state while the next
// waiting slave is found, then all discovered slaves are returned to waiting
// state and cached for subsequent ConfigureUnconfiguredNode calls.
func (c *CanOpenUC) ListAllUnconfiguredNodes() ([]entities.LSSIdentity, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lssInventoryReady {
		return append([]entities.LSSIdentity(nil), c.lssInventory...), nil
	}

	found := make([]entities.LSSIdentity, 0)
	if c.lssSelected {
		found = append(found, c.lssIdentity)
	}
	for len(found) < 127 {
		identity, ok, err := c.fastscanOneLocked()
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		found = append(found, identity)
	}

	if len(found) > 0 {
		if err := c.network.Send(lssMasterID, []byte{0x04, 0, 0, 0, 0, 0, 0, 0}); err != nil {
			return nil, err
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.lssSelected = false
	c.lssIdentity = entities.LSSIdentity{}
	c.lssInventory = append([]entities.LSSIdentity(nil), found...)
	c.lssInventoryReady = len(found) > 0
	return append([]entities.LSSIdentity(nil), found...), nil
}

var lssBitrateIndex = map[int]byte{
	1000000: 0, 800000: 1, 500000: 2, 250000: 3,
	125000: 4, 50000: 5, 20000: 6, 10000: 7,
}

func (c *CanOpenUC) selectLSSIdentityLocked(identity entities.LSSIdentity) error {
	words := []uint32{identity.VendorID, identity.ProductCode, identity.Revision, identity.SerialNumber}
	for index, value := range words {
		request := make([]byte, 8)
		request[0] = byte(0x40 + index)
		binary.LittleEndian.PutUint32(request[1:5], value)
		if index < len(words)-1 {
			if err := c.network.Send(lssMasterID, request); err != nil {
				return err
			}
			time.Sleep(time.Millisecond)
			continue
		}
		frame, err := c.lssExchange(request, 0x44)
		if err != nil {
			return err
		}
		if frame == nil {
			return errors.New("LSS identity did not match a waiting node")
		}
	}
	return nil
}

// ConfigureUnconfiguredNode configures the discovered node addressed by its
// unique LSS identity key, then removes it from the cached inventory.
func (c *CanOpenUC) ConfigureUnconfiguredNode(uniqueNodeID string, nodeID, baudRate int) error {
	if nodeID < 1 || nodeID > 127 {
		return fmt.Errorf("node ID %d is outside the valid range 1..127", nodeID)
	}
	bitrateIndex, ok := lssBitrateIndex[baudRate]
	if !ok {
		return fmt.Errorf("unsupported CAN baud rate %d; supported rates: 1000000, 800000, 500000, 250000, 125000, 50000, 20000, 10000", baudRate)
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.lssSelected && c.lssIdentity.UniqueNodeID == uniqueNodeID {
		// The Fastscan-selected device is already in configuration state.
	} else if c.lssSelected {
		return errors.New("the selected LSS identity does not match the requested node")
	} else if c.lssInventoryReady {
		identity := entities.LSSIdentity{}
		found := false
		for _, candidate := range c.lssInventory {
			if candidate.UniqueNodeID == uniqueNodeID {
				identity, found = candidate, true
				break
			}
		}
		if !found {
			return errors.New("unique node ID was not present in the discovered-node inventory")
		}
		if err := c.selectLSSIdentityLocked(identity); err != nil {
			return err
		}
		c.lssIdentity, c.lssSelected = identity, true
	} else {
		return errors.New("no LSS node is selected or enumerated; GET /lss/node or /lss/nodes first")
	}

	frame, err := c.lssExchange([]byte{0x13, 0, bitrateIndex, 0, 0, 0, 0, 0}, 0x13)
	if err != nil {
		return err
	}
	if frame == nil {
		return errors.New("LSS bit-rate configuration was not acknowledged; the selected device may not support LSS bit-rate changes")
	}
	if frame.DLC > 1 && frame.Data[1] != 0 {
		return fmt.Errorf("LSS bit-rate configuration rejected with code %d", frame.Data[1])
	}

	frame, err = c.lssExchange([]byte{0x11, byte(nodeID), 0, 0, 0, 0, 0, 0}, 0x11)
	if err != nil {
		return err
	}
	if frame == nil {
		return errors.New("LSS node-ID configuration was not acknowledged")
	}
	if frame.DLC > 1 && frame.Data[1] != 0 {
		return fmt.Errorf("LSS node-ID configuration rejected with code %d", frame.Data[1])
	}

	frame, err = c.lssExchange([]byte{0x17, 0, 0, 0, 0, 0, 0, 0}, 0x17)
	if err != nil {
		return err
	}
	if frame == nil {
		return errors.New("LSS store configuration was not acknowledged")
	}
	if frame.DLC > 1 && frame.Data[1] != 0 {
		return fmt.Errorf("LSS store configuration rejected with code %d", frame.Data[1])
	}

	if err := c.network.Send(lssMasterID, []byte{0x15, 0, 100, 0, 0, 0, 0, 0}); err != nil {
		return err
	}
	if err := c.network.Send(lssMasterID, []byte{0x04, 0, 0, 0, 0, 0, 0, 0}); err != nil {
		return err
	}
	c.lssSelected = false
	c.lssIdentity = entities.LSSIdentity{}
	if c.lssInventoryReady {
		for index, candidate := range c.lssInventory {
			if candidate.UniqueNodeID == uniqueNodeID {
				c.lssInventory = append(c.lssInventory[:index], c.lssInventory[index+1:]...)
				break
			}
		}
		if len(c.lssInventory) == 0 {
			c.lssInventory = nil
			c.lssInventoryReady = false
		}
	}
	return nil
}
