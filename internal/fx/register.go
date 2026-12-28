package fx

import (
	"fmt"
	"strconv"
)

// Settings are the exporter's own facts that change how a rule reads.
type Settings struct {
	Business           string `json:"business"`
	Market             Market `json:"market"`
	ResidentIndividual bool   `json:"residentIndividual"` // India: changes the services EDF
}

// Register is everything in the data file. It is a planning list kept by the
// exporter, not a statutory record: the bank's EDPMS entry is the record.
type Register struct {
	Version   int        `json:"version"`
	Settings  Settings   `json:"settings"`
	Shipments []Shipment `json:"shipments"`
	NextID    int        `json:"nextId"`
}

// New is an empty register for an Indian exporter.
func New() *Register {
	return &Register{Version: 1, Settings: Settings{Market: India}, Shipments: []Shipment{}, NextID: 1}
}

// Normalise fills what an older or hand-edited file may lack.
func (r *Register) Normalise() {
	if r.Version == 0 {
		r.Version = 1
	}
	if r.Settings.Market == "" {
		r.Settings.Market = India
	}
	if r.Shipments == nil {
		r.Shipments = []Shipment{}
	}
	for i := range r.Shipments {
		if r.Shipments[i].Receipts == nil {
			r.Shipments[i].Receipts = []Receipt{}
		}
	}
	if r.NextID < 1 {
		r.NextID = 1
	}
}

func (r *Register) index(id string) int {
	for i, s := range r.Shipments {
		if s.ID == id {
			return i
		}
	}
	return -1
}

// Find returns a shipment by id.
func (r *Register) Find(id string) (Shipment, bool) {
	if i := r.index(id); i >= 0 {
		return r.Shipments[i], true
	}
	return Shipment{}, false
}

// Put adds a shipment (empty ID) or replaces one. Its receipts are kept from
// the stored copy: they are changed only through AddReceipt and RemoveReceipt.
// A reference already used by another shipment, ignoring case, spaces and
// punctuation, is refused.
func (r *Register) Put(in Shipment, today Date) (Shipment, error) {
	at := -1
	if in.ID != "" {
		if at = r.index(in.ID); at < 0 {
			return Shipment{}, fmt.Errorf("no shipment with id %q", in.ID)
		}
	}
	if err := in.Validate(today); err != nil {
		return Shipment{}, err
	}
	key := RefKey(in.Ref)
	for i, s := range r.Shipments {
		if i != at && RefKey(s.Ref) == key {
			return Shipment{}, fmt.Errorf("%q looks like shipment %q already on the list; open that one instead", in.Ref, s.Ref)
		}
	}
	if at < 0 {
		in.ID = strconv.Itoa(r.NextID)
		r.NextID++
		in.RecordedOn = today
		in.Receipts = []Receipt{}
		r.Shipments = append(r.Shipments, in)
		return in, nil
	}
	in.RecordedOn = r.Shipments[at].RecordedOn
	in.Receipts = r.Shipments[at].Receipts
	r.Shipments[at] = in
	return in, nil
}

// Remove deletes a shipment.
func (r *Register) Remove(id string) bool {
	at := r.index(id)
	if at < 0 {
		return false
	}
	r.Shipments = append(r.Shipments[:at], r.Shipments[at+1:]...)
	return true
}

// AddReceipt records an amount credited. A receipt dated after today is
// refused: it has not happened.
func (r *Register) AddReceipt(id string, rc Receipt, today Date) (Shipment, error) {
	at := r.index(id)
	if at < 0 {
		return Shipment{}, fmt.Errorf("no shipment with id %q", id)
	}
	if rc.On.Zero() {
		return Shipment{}, fmt.Errorf("enter the date the bank credited it")
	}
	if rc.On.After(today) {
		return Shipment{}, fmt.Errorf("the date %s is after today; record a receipt once it has arrived", rc.On)
	}
	if rc.Amount <= 0 {
		return Shipment{}, fmt.Errorf("enter the amount received, above zero")
	}
	if len(rc.Note) > 200 {
		return Shipment{}, fmt.Errorf("the note is too long")
	}
	rc.RecordedOn = today
	r.Shipments[at].Receipts = append(r.Shipments[at].Receipts, rc)
	return r.Shipments[at], nil
}

// RemoveReceipt deletes one receipt, typed in error.
func (r *Register) RemoveReceipt(id string, index int) (Shipment, error) {
	at := r.index(id)
	if at < 0 {
		return Shipment{}, fmt.Errorf("no shipment with id %q", id)
	}
	list := r.Shipments[at].Receipts
	if index < 0 || index >= len(list) {
		return Shipment{}, fmt.Errorf("no receipt %d on that shipment", index)
	}
	r.Shipments[at].Receipts = append(list[:index:index], list[index+1:]...)
	return r.Shipments[at], nil
}
