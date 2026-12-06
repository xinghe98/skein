-- Built-in ported plugin: Flash Jump (inspired by folke/flash.nvim)
-- Override by creating ~/.skein/plugins/flash/init.lua.
skein.flash.configure({
  labels_qwerty = "asdfghjklqwertyuiopzxcvbnm",
  labels_colemak = "arstdhneioqwfpgjluyzxcvbkm",
  smartcase = true,
})

skein.keymap.set("n", "s", "nav.flash", {
  context = "global",
  desc = "Flash jump",
})
