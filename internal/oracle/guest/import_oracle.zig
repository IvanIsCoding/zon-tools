//! Language-level ZON oracle using `@import("*.zon")` instead of `std.zig.Zoir`.
//! Expects a generated `fixtures.zig` in the same directory calling `emit` per fixture.

const std = @import("std");
const fixtures = @import("fixtures.zig");

pub fn main(init: std.process.Init) !void {
    var out_buf: [65536]u8 = undefined;
    var stdout = std.Io.File.stdout().writerStreaming(init.io, &out_buf);
    var jw: std.json.Stringify = .{ .writer = &stdout.interface };
    try jw.beginObject();
    try fixtures.run(&jw, emit);
    try jw.endObject();
    try stdout.interface.writeByte('\n');
    try stdout.interface.flush();
}

/// Emits one named fixture as a typed JSON node.
pub fn emit(jw: *std.json.Stringify, name: []const u8, comptime value: anytype) !void {
    try jw.objectField(name);
    try writeValue(jw, value);
}

fn writeKindHeader(jw: *std.json.Stringify, kind: []const u8) !void {
    try jw.beginObject();
    try jw.objectField("kind");
    try jw.write(kind);
    try jw.objectField("value");
}

fn writeBytes(jw: *std.json.Stringify, bytes: []const u8) !void {
    if (std.unicode.utf8ValidateSlice(bytes)) {
        try jw.write(bytes);
        return;
    }
    var enc_buf: [4096]u8 = undefined;
    const encoded = std.base64.standard.Encoder.encode(&enc_buf, bytes);
    try jw.beginObject();
    try jw.objectField("base64");
    try jw.write(encoded);
    try jw.endObject();
}

fn writeKindValue(jw: *std.json.Stringify, kind: []const u8, value: anytype) !void {
    try writeKindHeader(jw, kind);
    try jw.write(value);
    try jw.endObject();
}

fn writeKindBytes(jw: *std.json.Stringify, kind: []const u8, bytes: []const u8) !void {
    try writeKindHeader(jw, kind);
    try writeBytes(jw, bytes);
    try jw.endObject();
}

fn writeFloat(jw: *std.json.Stringify, f: f64) !void {
    if (std.math.isNan(f)) {
        try writeKindValue(jw, "float", "nan");
    } else if (std.math.isPositiveInf(f)) {
        try writeKindValue(jw, "float", "inf");
    } else if (std.math.isNegativeInf(f)) {
        try writeKindValue(jw, "float", "-inf");
    } else {
        var buf: [32]u8 = undefined;
        const bits: u64 = @bitCast(f);
        const hex = try std.fmt.bufPrint(&buf, "{x}", .{bits});
        try writeKindValue(jw, "float", hex);
    }
}

fn writeValue(jw: *std.json.Stringify, comptime value: anytype) !void {
    const T = @TypeOf(value);
    switch (@typeInfo(T)) {
        .null => try writeKindValue(jw, "null", null),
        .bool => try writeKindValue(jw, "bool", value),
        .comptime_int => try writeKindValue(jw, "integer", std.fmt.comptimePrint("{d}", .{value})),
        .comptime_float, .float => try writeFloat(jw, @as(f64, value)),
        .enum_literal => try writeKindBytes(jw, "enum", @tagName(value)),
        .pointer => |ptr| {
            // String literals have type `*const [N:0]u8`.
            const child = @typeInfo(ptr.child);
            if (ptr.size == .one and child == .array and child.array.child == u8) {
                try writeKindBytes(jw, "string", value[0..]);
            } else {
                @compileError("unsupported pointer type in ZON import: " ++ @typeName(T));
            }
        },
        .array => |arr| {
            if (arr.len == 0) {
                try writeKindValue(jw, "empty", null);
                return;
            }
            try writeKindHeader(jw, "array");
            try jw.beginArray();
            inline for (value) |elem| {
                try writeValue(jw, elem);
            }
            try jw.endArray();
            try jw.endObject();
        },
        .@"struct" => |s| {
            if (s.field_names.len == 0) {
                try writeKindValue(jw, "empty", null);
                return;
            }
            if (s.is_tuple) {
                try writeKindHeader(jw, "array");
                try jw.beginArray();
                inline for (s.field_names) |field_name| {
                    try writeValue(jw, @field(value, field_name));
                }
                try jw.endArray();
                try jw.endObject();
            } else {
                try writeKindHeader(jw, "object");
                try jw.beginArray();
                inline for (s.field_names) |field_name| {
                    try jw.beginObject();
                    try jw.objectField("name");
                    try writeBytes(jw, field_name);
                    try jw.objectField("value");
                    try writeValue(jw, @field(value, field_name));
                    try jw.endObject();
                }
                try jw.endArray();
                try jw.endObject();
            }
        },
        else => @compileError("unsupported type in ZON import: " ++ @typeName(T)),
    }
}
