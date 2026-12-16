package factory

import (
	"encoding/json"
	"sort"
)

func (o *paymentOrder) UnmarshalJSON(raw []byte) error {
	var wrapper struct {
		Order json.RawMessage `json:"order"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return err
	}
	if len(wrapper.Order) > 0 && string(wrapper.Order) != "null" {
		o.Nested = &orderData{}
		return json.Unmarshal(wrapper.Order, o.Nested)
	}
	return json.Unmarshal(raw, &o.orderData)
}

// Live worlds key order lines by line id. Older fixtures use a list.
func (o *orderData) UnmarshalJSON(raw []byte) error {
	type plain orderData
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	lines := fields["lines"]
	delete(fields, "lines")
	rest, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	var decoded plain
	if err = json.Unmarshal(rest, &decoded); err != nil {
		return err
	}
	if len(lines) > 0 && string(lines) != "null" {
		if err = json.Unmarshal(lines, &decoded.LineItems); err != nil {
			var keyed map[string]json.RawMessage
			if err = json.Unmarshal(lines, &keyed); err != nil {
				return err
			}
			ids := make([]string, 0, len(keyed))
			for id := range keyed {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			for _, id := range ids {
				holder := plain{}
				single, _ := json.Marshal([]json.RawMessage{keyed[id]})
				if err = json.Unmarshal(single, &holder.LineItems); err != nil {
					return err
				}
				if holder.LineItems[0].ID == "" {
					holder.LineItems[0].ID = id
				}
				decoded.LineItems = append(decoded.LineItems, holder.LineItems[0])
			}
		}
	}
	*o = orderData(decoded)
	return nil
}
