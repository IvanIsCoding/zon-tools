//! Freestanding Wasm test guest for the Zig ZON oracle.
//! Each fixture runs in a fresh Wasm instance.

const std = @import("std");
const Zoir = std.zig.Zoir;
const allocator = std.heap.wasm_allocator;

extern "host" fn event(kind: [*]const u8, kind_len: usize, data: [*]const u8, data_len: usize) void;

fn emit(kind: []const u8, data: []const u8) void {
    event(kind.ptr, kind.len, data.ptr, data.len);
}

/// Allocates a sentinel-terminated input buffer in Wasm linear memory.
export fn input(len: usize) usize {
    const source = allocator.allocSentinel(u8, len, 0) catch @trap();
    return @intFromPtr(source.ptr);
}

/// Parses and validates a ZON document.
/// Returns 0 if rejected by Zig, 1 if accepted. Allocation or guest failures trap.
export fn inspect(ptr: [*:0]u8, len: usize) u32 {
    var tree = std.zig.Ast.parse(allocator, ptr[0..len :0], .{ .mode = .zon }) catch @trap();
    defer tree.deinit(allocator);
    if (tree.errors.len != 0) return 0;
    const ir = std.zig.ZonGen.generate(allocator, tree, .{ .parse_str_lits = true }) catch @trap();
    defer ir.deinit(allocator);
    if (ir.hasCompileErrors()) return 0;
    visit(&ir, .root);
    return 1;
}

fn visit(ir: *const Zoir, idx: Zoir.Node.Index) void {
    var buf: [64]u8 = undefined;
    switch (idx.get(ir)) {
        .true => emit("bool", "true"),
        .false => emit("bool", "false"),
        .null => emit("null", ""),
        .empty_literal => emit("empty", ""),
        .nan => emit("float", "nan"),
        .pos_inf => emit("float", "inf"),
        .neg_inf => emit("float", "-inf"),
        .float_literal => |v| {
            // Compare binary64 bits for exactly representable float fixtures.
            const bits: u64 = @bitCast(@as(f64, @floatCast(v)));
            emit("float", std.fmt.bufPrint(&buf, "{x}", .{bits}) catch @trap());
        },
        .char_literal => |v| emit("character", std.fmt.bufPrint(&buf, "{d}", .{v}) catch @trap()),
        .enum_literal => |v| emit("enum", v.get(ir)),
        .string_literal => |v| emit("string", v),
        .int_literal => |v| switch (v) {
            .small => |n| emit("integer", std.fmt.bufPrint(&buf, "{d}", .{n}) catch @trap()),
            .big => |n| emit("integer", n.toStringAlloc(allocator, 10, .lower) catch @trap()),
        },
        .struct_literal => |obj| {
            emit("object", "");
            for (obj.names, 0..) |name, i| {
                emit("field", name.get(ir));
                visit(ir, obj.vals.at(@intCast(i)));
            }
            emit("end", "");
        },
        .array_literal => |items| {
            emit("array", "");
            for (0..items.len) |i| visit(ir, items.at(@intCast(i)));
            emit("end", "");
        },
    }
}
