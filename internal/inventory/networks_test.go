package inventory

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestNetworkReferences(t *testing.T) {
	for _, tc := range []struct {
		spec string
		pod  bool
		refs []string
	}{
		{`{}`, true, nil},
		{`{"domain":{"devices":{"autoattachPodInterface":false}}}`, false, nil},
		{`{"networks":[{"multus":{"networkName":"lan"}},{"multus":{"networkName":"lab/lan"}}]}`, false, []string{"lab/lan"}},
		{`{"networks":[{"pod":{}},{"multus":{"networkName":"shared/lan"}}]}`, true, []string{"shared/lan"}},
	} {
		var o object
		if err := json.Unmarshal([]byte(`{"metadata":{"namespace":"lab","name":"guest"},"spec":{"template":{"spec":`+tc.spec+`}}}`), &o); err != nil {
			t.Fatal(err)
		}
		v := projectVMs([]*object{&o}, nil, nil)[0]
		if v.PodNetwork != tc.pod || !slices.Equal(v.NetworkRefs, tc.refs) {
			t.Fatalf("%s: pod %v, references %v", tc.spec, v.PodNetwork, v.NetworkRefs)
		}
	}
}
