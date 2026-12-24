"""Makes Qwen3-TTS quick on a processor without half precision, with its weights whole: the big linear layers stay in
bfloat16 and are widened to float32 as they are used; everything else is float32."""
import torch, torch.nn as nn, torch.nn.functional as F

room = {}

def wide(w):
    """The weights in float32, in memory that is kept: asking for it each time is what takes long."""
    if w.numel() not in room:
        room[w.numel()] = torch.empty(w.numel(), dtype=torch.float32)
    b = room[w.numel()].view(w.shape)
    b.copy_(w)
    return b

class Wide(nn.Module):
    def __init__(self, c):
        super().__init__()
        self.weight, self.bias = c.weight, c.bias
        self.in_features, self.out_features = c.in_features, c.out_features
        self.kept = True
    def forward(self, x):
        return F.linear(x, wide(self.weight), None if self.bias is None else self.bias.to(torch.float32))

def quick(tts):
    talker = tts.model.talker
    kept, n = set(), 0
    def walk(mod):
        nonlocal n
        for name, c in mod.named_children():
            if type(c) is nn.Linear and c.weight.numel() > 1_000_000:
                w = Wide(c); setattr(mod, name, w); kept.update(id(p) for p in w.parameters()); n += 1
            else:
                walk(c)
    walk(talker.model)  # the small predictor goes whole to float32
    for mod in talker.modules():  # the big embeddings stay as they are too
        if isinstance(mod, nn.Embedding) and mod.weight.numel() > 50_000_000:
            kept.add(id(mod.weight))
            mod.register_forward_hook(lambda _m, _i, out: out.float())
    for p in talker.parameters():
        if id(p) not in kept: p.data = p.data.float()
    for b in talker.buffers():
        if b.is_floating_point(): b.data = b.data.float()
    tts.model.speech_tokenizer.model.float()
    print("widened", n, "layers", flush=True)
