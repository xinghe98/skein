-- Built-in ported plugin: Which-Key (inspired by folke/which-key.nvim)
-- Override by creating ~/.skein/plugins/which-key/init.lua.
skein.whichkey.configure({
  delay_ms = 250,
  groups = {
    ["<Leader>a"] = { id = "approval", label = "+approval" },
    ["<Leader>g"] = { id = "diff", label = "+diff" },
    ["<Leader>o"] = { id = "open", label = "+open" },
    ["<Leader>p"] = { id = "picker", label = "+picker" },
    ["["]         = { id = "prev", label = "+prev" },
    ["]"]         = { id = "next", label = "+next" },
    ["z"]         = { id = "fold_view", label = "+fold/view" },
    ["y"]         = { id = "yank", label = "+yank" },
    ["<C-w>"]     = { id = "window", label = "+window" },
  },
})
