# zon-tools

This repository contains tools for working with Zig Object Notation files (`.zon`).

The tools and the library are written in Go on purpose. While using Zig's built-in support
for Zon would have simplified the project, it introduces a dependency on Zig. Because `zon-tools`
is conceptually intended for Zig build systems (a.k.a. mutating `build.zig.zon`), that can potentially
become a circular dependency so Go came to break the cycle.

## Main tools

The two main tools `zon-tools` provides are `zon-edit` and `zonq`.

To install from GitHub:

```sh
go install github.com/IvanIsCoding/zon-tools/cmd/zon-edit@latest
go install github.com/IvanIsCoding/zon-tools/cmd/zonq@latest
```

`zon-edit` is a tool to edit Zon files in place. It is inspired by [Bazel's `buildozer`](https://github.com/bazel-contrib/buildtools/blob/main/buildozer/README.md) and [`cargo-edit`](https://github.com/killercup/cargo-edit). It is meant to modify `build.zig.zon` files, although any Zon file can be edited.

`zonq` is a tool to query Zon files. It is inspired by [`jq`](https://jqlang.org/) and [`gojq`](https://github.com/itchyny/gojq). It can query Zon files and output results in Zon, JSON, and raw strings.

## Quick Start

Query a `build.zig.zon` with `zonq`:

```sh
zonq --format=plain '.name' build.zig.zon
# Outputs: toolbox
```

Edit a `build.zig.zon` in place with `zon-edit`:

```sh
zon-edit --file build.zig.zon \
    remove '.dependencies.@"wire-format".lazy'
```

With the `--then` keyword, you can perform multiple steps in a single command:

```sh
zon-edit --file build.zig.zon \
      set .version '"1.3.0"' \
      --then set .minimum_zig_version '"0.17.1"'
```

<details>
    <summary>Example <code>build.zig.zon</code></summary>
    <pre><code>.{
        .name = .toolbox,
        .version = "1.2.0",
        .fingerprint = 0xe193afc6b40ee46b,
        .minimum_zig_version = "0.16.0",
        .dependencies = .{
            // Comments and formatting are preserved by zon-edit.
            .@"wire-format" = .{
                .url = "https://example.org/codec/archive/v0.0.0.tar.gz",
                .hash = "codec-0.0.0-f1TsMLQ9AADsNCjypLj2ndLsvcSlAdPsdaosll7LmJoD",
                .lazy = true,
            },
        },
        .paths = .{ "build.zig", "build.zig.zon", "src", "LICENSE" },
    }</code></pre>
</details>

## Library

The library that powers `zon-edit` and `zonq` is called `zonlib`. It is provided separately in this repository as well.

`zonlib` can parse and serialize Zon files. 

## Internal Tools

In addition to `zon-edit` and `zonq`, two CLIs are available: `zon2json` and `astjson2zon`.

`zon2json` does what its names implies: it can convert Zon to JSON, but with the catch that it includes the types of the Zon nodes. Not every Zon value can be represented as JSON, so this was done to prevent losing information.

`astjson2zon` takes the output of `zon2json` and produces a Zon file again.

The tools are conceptually useful for understanding how the other tools work. `zon-edit` is based on [json-patch](https://github.com/evanphx/json-patch) and `zonq` is based on `gojq`. They operate on the Zon -> JSON -> operation -> Zon chain. I tried my best not to reinvent the wheel.

## Local Development

This project uses [Mage](https://magefile.org/). Mage can be installed with `go install github.com/magefile/mage@latest`. 

The `mage` commands are:

```sh
mage build                    # Compile zonlib and all CLI commands
mage test                     # Run the Go test suite
mage generate                 # Rebuild zonlib/parser_generated.go from grammar/zon.peg
mage oracle                   # Run the Zig 0.17.1 Wasm reference oracle tests
```

Notice that `mage oracle` needs `zig` installed locally.

## Large Language Models Disclosure

This repository is the product of Gemini 4 Neon. At the moment, it is vibe-coded and I am digesting the codebase.

I will strive to simplify the project such that it is understandable by humans and can be used in production. But as of now, it's not mature yet.

## License

This project is licensed under the MIT License and Apache 2.0 licenses. See the [LICENSE](LICENSE) file for details. The `licenses/` folder contains the copyright for third-party code included in the repository.
