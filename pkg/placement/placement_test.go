package placement

import (
	"strings"
	"testing"

	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/task"
)

func mkNode(id string, ollamaReady bool, vramTotal, vramUsed uint64, tools []string, models ...*node.ModelInfo) *node.Node {
	return &node.Node{
		ID: id,
		Snapshot: &node.Snapshot{
			OllamaReady:     ollamaReady,
			VramTotalMb:     vramTotal,
			VramUsedMb:      vramUsed,
			ToolNames:       tools,
			AvailableModels: models,
		},
	}
}

func mkModel(name string, params, quant string, vram uint64) *node.ModelInfo {
	return &node.ModelInfo{
		Name:   name,
		Params: params,
		Quant:  quant,
		Status: node.ModelLoaded,
		VramMb: vram,
	}
}

func TestPickNoNodes(t *testing.T) {
	res := Pick(nil, task.StepRequirements{}, nil)
	if res.Reason != NoNodesOnline {
		t.Fatalf("reason = %v, want NoNodesOnline", res.Reason)
	}
	res = Pick([]*node.Node{mkNode("n1", false, 0, 0, nil, mkModel("m", "7B", "Q4_K_M", 0))}, task.StepRequirements{}, nil)
	if res.Reason != NoNodesOnline {
		t.Fatalf("ollama not ready: reason = %v, want NoNodesOnline", res.Reason)
	}
}

func TestPickRequiredTools(t *testing.T) {
	n := mkNode("n1", true, 0, 0, []string{"read_file"}, mkModel("m", "7B", "Q4_K_M", 0))
	res := Pick([]*node.Node{n}, task.StepRequirements{RequiredTools: []string{"fs__read"}}, nil)
	if res.Reason != NoMatchingTool {
		t.Fatalf("reason = %v, want NoMatchingTool", res.Reason)
	}
	res = Pick([]*node.Node{n}, task.StepRequirements{RequiredTools: []string{"read_file"}}, nil)
	if res.Reason != PlacementOK || res.Node == nil || res.ModelName != "m" {
		t.Fatalf("res = %+v", res)
	}
}

func TestPickNeedsGPUSkipsCPUOnlyNode(t *testing.T) {
	n := mkNode("n1", true, 0, 0, nil, mkModel("m", "70B", "Q4_K_M", 0))
	res := Pick([]*node.Node{n}, task.StepRequirements{NeedsGPU: true}, nil)
	if res.Reason == PlacementOK {
		t.Fatal("CPU-only node must not satisfy NeedsGPU")
	}
}

func TestPickPrefersSmallerModelWhenLight(t *testing.T) {
	small := mkModel("small:1b", "1B", "Q4_K_M", 700)
	big := mkModel("big:70b", "70B", "Q4_K_M", 40000)
	n := mkNode("n1", true, 0, 0, nil, big, small) // map order irrelevant
	res := Pick([]*node.Node{n}, task.StepRequirements{PreferLight: true}, nil)
	if res.ModelName != "small:1b" {
		t.Fatalf("PreferLight picked %q, want small:1b", res.ModelName)
	}
}

func TestPickPrefersLargerModelWhenCapable(t *testing.T) {
	small := mkModel("small:1b", "1B", "Q4_K_M", 700)
	big := mkModel("big:70b", "70B", "Q4_K_M", 40000)
	n := mkNode("n1", true, 0, 0, nil, small, big)
	res := Pick([]*node.Node{n}, task.StepRequirements{PreferCapable: true}, nil)
	if res.ModelName != "big:70b" {
		t.Fatalf("PreferCapable picked %q, want big:70b", res.ModelName)
	}
}

func TestPickWarmModelWins(t *testing.T) {
	cold := mkModel("cold:7b", "7B", "Q4_K_M", 0)
	cold.Status = node.ModelAvailable
	warm := mkModel("warm:7b", "7B", "Q4_K_M", 4000)

	coldNode := mkNode("n-cold", true, 0, 0, nil, cold)
	warmNode := mkNode("n-warm", true, 0, 0, nil, warm)
	warmNode.Snapshot.LoadedModels = []*node.ModelInfo{warm}

	res := Pick([]*node.Node{coldNode, warmNode}, task.StepRequirements{}, nil)
	if res.Node.ID != "n-warm" {
		t.Fatalf("picked %s, want warm node n-warm", res.Node.ID)
	}
}

func TestPickTieBreakByNodeID(t *testing.T) {
	m := func() *node.ModelInfo { return mkModel("m:7b", "7B", "Q4_K_M", 4000) }
	a := mkNode("aaa", true, 0, 0, nil, m())
	b := mkNode("bbb", true, 0, 0, nil, m())
	res := Pick([]*node.Node{b, a}, task.StepRequirements{}, nil)
	if res.Node.ID != "aaa" {
		t.Fatalf("tie should go to lowest node ID, got %s", res.Node.ID)
	}
}

func TestPickExcludesEmbeddingModels(t *testing.T) {
	embed := &node.ModelInfo{Name: "nomic-embed", IsEmbedding: true}
	chat := mkModel("llama3.1", "8B", "Q4_K_M", 0)
	n := mkNode("n1", true, 0, 0, nil, embed, chat)
	res := Pick([]*node.Node{n}, task.StepRequirements{}, nil)
	if res.Reason != PlacementOK || res.ModelName != "llama3.1" {
		t.Fatalf("res = %+v model=%q", res, res.ModelName)
	}
}

func TestPickReturnsClone(t *testing.T) {
	n := mkNode("n1", true, 0, 0, []string{"read_file"}, mkModel("m", "7B", "Q4_K_M", 0))
	res := Pick([]*node.Node{n}, task.StepRequirements{}, nil)
	res.Node.Snapshot.ToolNames[0] = "mutated"
	res.Node.Snapshot.AvailableModels[0].Name = "mutated"
	if n.Snapshot.AvailableModels[0].Name == "mutated" {
		t.Fatal("Pick must return a clone; mutating the result mutated the input")
	}
}

func TestHasTools(t *testing.T) {
	w := &node.Snapshot{ToolNames: []string{"read_file", "fs__read"}}
	if !HasTools(w, nil) {
		t.Fatal("empty requirements always pass")
	}
	if !HasTools(w, []string{"read_file", "fs__read"}) {
		t.Fatal("all present should pass")
	}
	if HasTools(w, []string{"shell_exec"}) {
		t.Fatal("missing tool must fail")
	}
}

func TestModelFootprintMB(t *testing.T) {
	if got := ModelFootprintMB(&node.ModelInfo{VramMb: 1234}); got != 1234 {
		t.Fatalf("reported VRAM should win: %d", got)
	}
	// 4B params at Q4 (~0.55) => 4 * 0.55 * 1024 = 2252.8 => 2252
	if got := ModelFootprintMB(&node.ModelInfo{Params: "4B", Quant: "Q4_K_M"}); got != 2252 {
		t.Fatalf("estimate = %d, want 2252", got)
	}
}

func TestFitsHardware(t *testing.T) {
	cpuNode := &node.Snapshot{VramTotalMb: 0}
	if !fitsHardware(cpuNode, &node.ModelInfo{Params: "70B", Quant: "Q8_0"}, true, 0) {
		t.Fatal("CPU-only nodes always pass")
	}
	gpu := &node.Snapshot{VramTotalMb: 16000}
	fits := &node.ModelInfo{VramMb: 8000} // 8000 <= 16000*0.6=9600
	if !fitsHardware(gpu, fits, true, 0) {
		t.Fatal("8GB model should fit a 16GB card leaving room")
	}
	tooBig := &node.ModelInfo{VramMb: 12000}
	if fitsHardware(gpu, tooBig, true, 0) {
		t.Fatal("12GB model should not fit when leaving room (limit 9.6GB)")
	}
	if !fitsHardware(gpu, tooBig, false, 0) {
		t.Fatal("12GB model fits without leaving room")
	}
	// byte-unit guard: a value above 1TB in MB units is treated as bytes
	huge := &node.ModelInfo{VramMb: 8000 * 1024 * 1024} // 8GB expressed in bytes
	if !fitsHardware(gpu, huge, false, 0) {
		t.Fatal("byte-scale value should be normalised to MB and fit")
	}
}

func TestFitsHardwareVRAMOffload(t *testing.T) {
	// 16GB card with 12GB already used -> 4GB free VRAM; 32GB RAM, 8GB used -> ~24GB free
	gpu := &node.Snapshot{VramTotalMb: 16000, VramUsedMb: 12000, RamTotalMb: 32768, RamUsedMb: 8192}

	// 14GB model: must NOT be judged against total VRAM (old bug); 4GB VRAM +
	// 10GB RAM offload fits in 24GB free RAM
	if !fitsHardware(gpu, &node.ModelInfo{VramMb: 14000}, false, 0) {
		t.Fatal("14GB model should fit via 4GB free VRAM + 10GB RAM offload")
	}
	// 30GB model: 4GB VRAM + 26GB offload > 24GB free RAM -> no fit
	if fitsHardware(gpu, &node.ModelInfo{VramMb: 30000}, false, 0) {
		t.Fatal("30GB model must not fit: offload needs 26GB but only ~24GB RAM free")
	}

	// tight RAM: 4GB free VRAM, 2GB free RAM
	tight := &node.Snapshot{VramTotalMb: 16000, VramUsedMb: 12000, RamTotalMb: 20480, RamUsedMb: 18432}
	if !fitsHardware(tight, &node.ModelInfo{VramMb: 6000}, false, 0) {
		t.Fatal("6GB model should fit: 4GB VRAM + 2GB offload = 2GB free RAM")
	}
	if fitsHardware(tight, &node.ModelInfo{VramMb: 7000}, false, 0) {
		t.Fatal("7GB model must not fit: 3GB offload > 2GB free RAM")
	}

	// CPU-only node with known RAM: whole footprint must fit in free RAM
	cpu := &node.Snapshot{RamTotalMb: 16384, RamUsedMb: 8192}
	if !fitsHardware(cpu, &node.ModelInfo{VramMb: 8000}, false, 0) {
		t.Fatal("8GB model should fit in 8GB free RAM")
	}
	if fitsHardware(cpu, &node.ModelInfo{VramMb: 8200}, false, 0) {
		t.Fatal("8.2GB model must not fit in 8GB free RAM")
	}
}

func TestGetVRAMFree(t *testing.T) {
	if got := getVRAMFree(&node.Snapshot{VramTotalMb: 16000, VramUsedMb: 6000}); got != 10000 {
		t.Fatalf("free = %d", got)
	}
	if got := getVRAMFree(&node.Snapshot{VramTotalMb: 0, VramUsedMb: 0}); got != 0 {
		t.Fatalf("CPU node free = %d, want 0", got)
	}
	if got := getVRAMFree(&node.Snapshot{VramTotalMb: 100, VramUsedMb: 200}); got != 0 {
		t.Fatalf("over-used free = %d, want 0", got)
	}
}

func TestFitsHardwareRAMFallback(t *testing.T) {
	// CPU-only node with known RAM: model must fit in free RAM
	node16 := &node.Snapshot{RamTotalMb: 16384, RamUsedMb: 8192} // 8GB free
	if !fitsHardware(node16, &node.ModelInfo{VramMb: 7000}, false, 0) {
		t.Fatal("7GB model should fit in 8GB free RAM")
	}
	if fitsHardware(node16, &node.ModelInfo{VramMb: 9000}, false, 0) {
		t.Fatal("9GB model must not fit in 8GB free RAM")
	}
	if fitsHardware(node16, &node.ModelInfo{VramMb: 6000}, true, 0) {
		t.Fatal("6GB model must not fit when leaving room (60% of 8GB = 4.8GB)")
	}
	// unknown hardware (no RAM totals): allow the attempt
	unknown := &node.Snapshot{}
	if !fitsHardware(unknown, &node.ModelInfo{VramMb: 100000}, true, 0) {
		t.Fatal("unknown hardware should allow the attempt")
	}
	// over-used RAM reports zero free
	loaded := &node.Snapshot{RamTotalMb: 8000, RamUsedMb: 9000}
	if fitsHardware(loaded, &node.ModelInfo{VramMb: 100}, false, 0) {
		t.Fatal("over-used RAM must report 0 free")
	}
}

func TestPickFailsClearlyWhenNothingFits(t *testing.T) {
	// 8GB GPU, only a 70B Q4 model (~39GB) installed: capability matches,
	// memory does not -> clear NoFitMemory, not a silent over-VRAM pick
	big := mkModel("big:70b", "70B", "Q4_K_M", 0)
	n := mkNode("n1", true, 8000, 0, nil, big)
	res := Pick([]*node.Node{n}, task.StepRequirements{}, nil)
	if res.Reason != NoFitMemory {
		t.Fatalf("reason = %v, want NoFitMemory", res.Reason)
	}
	if res.Node != nil {
		t.Fatal("no node should be selected when nothing fits")
	}
	if msg := res.Reason.Message(); msg == "" || !strings.Contains(msg, "smaller model") {
		t.Fatalf("user-facing message unclear: %q", msg)
	}

	// same node with a small model added: placement succeeds again
	small := mkModel("small:1b", "1B", "Q4_K_M", 700)
	n2 := mkNode("n1", true, 8000, 0, nil, big, small)
	res = Pick([]*node.Node{n2}, task.StepRequirements{}, nil)
	if res.Reason != PlacementOK || res.ModelName != "small:1b" {
		t.Fatalf("with a fitting model: reason=%v model=%q", res.Reason, res.ModelName)
	}
}

func TestPickCapableBeatsWarmOnlyWhenPreferCapable(t *testing.T) {
	small := mkModel("small:1b", "1B", "Q4_K_M", 700)
	big := mkModel("big:8b", "8B", "Q4_K_M", 0)
	warmNode := mkNode("warm", true, 16000, 0, nil, small)
	warmNode.Snapshot.LoadedModels = []*node.ModelInfo{small} // warm = already in VRAM
	coldNode := mkNode("cold", true, 16000, 0, nil, big)

	// default (warm-first): the warm small node wins — fast TTFT
	r := Pick([]*node.Node{warmNode, coldNode}, task.StepRequirements{}, nil)
	if r.Reason != PlacementOK || r.ModelName != "small:1b" {
		t.Fatalf("warm-first: reason=%v model=%q, want small:1b", r.Reason, r.ModelName)
	}
	// PreferCapable (planner/coding/reasoning): the bigger cold model wins —
	// one cold load is worth it for quality
	r = Pick([]*node.Node{warmNode, coldNode}, task.StepRequirements{PreferCapable: true}, nil)
	if r.Reason != PlacementOK || r.ModelName != "big:8b" {
		t.Fatalf("capable-first: reason=%v model=%q, want big:8b", r.Reason, r.ModelName)
	}
}

func TestPickCapabilityMissIsNotFitMiss(t *testing.T) {
	// embedding model vs chat request: NoMatchingModel, not NoFitMemory
	embed := &node.ModelInfo{Name: "nomic-embed", IsEmbedding: true}
	n := mkNode("n1", true, 8000, 0, nil, embed)
	res := Pick([]*node.Node{n}, task.StepRequirements{}, nil)
	if res.Reason != NoMatchingModel {
		t.Fatalf("reason = %v, want NoMatchingModel", res.Reason)
	}
}

func TestFitsHardwareKVReserve(t *testing.T) {
	// 16GB VRAM, 16GB RAM with 14GB used -> 2GB free RAM
	n := &node.Snapshot{VramTotalMb: 16000, RamTotalMb: 16384, RamUsedMb: 14336}
	m := &node.ModelInfo{Name: "gemma4:26b", Params: "26B", Quant: "QAT", VramMb: 15000}
	// weights 15GB + KV@16k (~5.5GB) = ~20.5GB: needs 16GB VRAM + 4.5GB RAM > 2GB free -> no fit
	if fitsHardware(n, m, false, 0) {
		t.Fatal("26B with 16k context must not fit on 16GB VRAM + 2GB free RAM")
	}
	// a smaller context window shrinks the KV reserve enough to fit
	if !fitsHardware(n, m, false, 2048) {
		t.Fatal("26B with 2k context should fit (small KV reserve)")
	}
}
