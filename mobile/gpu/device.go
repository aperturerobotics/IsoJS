package gpu

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"
)

// Backend identifies the underlying graphics API.
type Backend string

const (
	// BackendMetal is the Metal API, used on Apple platforms.
	BackendMetal Backend = "Metal"
	// BackendVulkan is the Vulkan API, used on Linux and Android.
	BackendVulkan Backend = "Vulkan"
)

// Limits holds the WebGPU device limits required by the canvas specification.
type Limits struct {
	// MaxTextureDimension1D is the largest width of a 1D texture.
	MaxTextureDimension1D uint32
	// MaxTextureDimension2D is the largest width or height of a 2D texture.
	MaxTextureDimension2D uint32
	// MaxTextureDimension3D is the largest width, height or depth of a 3D texture.
	MaxTextureDimension3D uint32
	// MaxTextureArrayLayers is the most layers a 2D texture array has.
	MaxTextureArrayLayers uint32
	// MaxBindGroups is the most bind groups a pipeline layout has.
	MaxBindGroups uint32
	// MaxBindingsPerBindGroup is the most bindings in one bind group.
	MaxBindingsPerBindGroup uint32
	// MaxDynamicUniformBuffersPerPipeline is the most dynamic uniform buffers in a
	// pipeline layout.
	MaxDynamicUniformBuffersPerPipeline uint32
	// MaxDynamicStorageBuffersPerPipeline is the most dynamic storage buffers in a
	// pipeline layout.
	MaxDynamicStorageBuffersPerPipeline uint32
	// MaxSampledTexturesPerShaderStage is the most sampled textures a shader stage
	// uses.
	MaxSampledTexturesPerShaderStage uint32
	// MaxSamplersPerShaderStage is the most samplers a shader stage uses.
	MaxSamplersPerShaderStage uint32
	// MaxStorageBuffersPerShaderStage is the most storage buffers a shader stage
	// uses.
	MaxStorageBuffersPerShaderStage uint32
	// MaxStorageTexturesPerShaderStage is the most storage textures a shader stage
	// uses.
	MaxStorageTexturesPerShaderStage uint32
	// MaxUniformBuffersPerShaderStage is the most uniform buffers a shader stage
	// uses.
	MaxUniformBuffersPerShaderStage uint32
	// MaxUniformBufferBindingSize is the largest size of a uniform buffer binding,
	// in bytes.
	MaxUniformBufferBindingSize uint32
	// MaxStorageBufferBindingSize is the largest size of a storage buffer binding,
	// in bytes.
	MaxStorageBufferBindingSize uint32
	// MinUniformBufferOffsetAlignment is the alignment of a uniform buffer
	// binding's offset, in bytes; the device must offer no more.
	MinUniformBufferOffsetAlignment uint32
	// MinStorageBufferOffsetAlignment is the alignment of a storage buffer
	// binding's offset, in bytes; the device must offer no more.
	MinStorageBufferOffsetAlignment uint32
	// MaxVertexBuffers is the most vertex buffers a pipeline reads.
	MaxVertexBuffers uint32
	// MaxBufferSize is the largest size of a buffer, in bytes.
	MaxBufferSize uint64
	// MaxVertexAttributes is the most vertex attributes a pipeline reads.
	MaxVertexAttributes uint32
	// MaxVertexBufferArrayStride is the largest stride of a vertex buffer's array,
	// in bytes.
	MaxVertexBufferArrayStride uint32
	// MaxInterStageShaderVariables is the most variables passed between the vertex
	// and fragment stages.
	MaxInterStageShaderVariables uint32
	// MaxColorAttachments is the most color attachments in a render pass.
	MaxColorAttachments uint32
	// MaxColorAttachmentBytesPerSample is the most bytes per sample all color
	// attachments of a render pass take.
	MaxColorAttachmentBytesPerSample uint32
	// MaxComputeWorkgroupStorageSize is the most workgroup storage a compute
	// shader uses, in bytes.
	MaxComputeWorkgroupStorageSize uint32
	// MaxComputeInvocationsPerWorkgroup is the most invocations in one compute
	// workgroup.
	MaxComputeInvocationsPerWorkgroup uint32
	// MaxComputeWorkgroupSizeX is the largest X size of a compute workgroup.
	MaxComputeWorkgroupSizeX uint32
	// MaxComputeWorkgroupSizeY is the largest Y size of a compute workgroup.
	MaxComputeWorkgroupSizeY uint32
	// MaxComputeWorkgroupSizeZ is the largest Z size of a compute workgroup.
	MaxComputeWorkgroupSizeZ uint32
	// MaxComputeWorkgroupsPerDimension is the most workgroups a compute dispatch
	// runs in one dimension.
	MaxComputeWorkgroupsPerDimension uint32
}

// DeviceLimits returns the minimum WebGPU limits required for GPU canvases.
func DeviceLimits() Limits {
	return Limits{
		MaxTextureDimension1D:               4096,
		MaxTextureDimension2D:               4096,
		MaxTextureDimension3D:               2048,
		MaxTextureArrayLayers:               256,
		MaxBindGroups:                       4,
		MaxBindingsPerBindGroup:             1000,
		MaxDynamicUniformBuffersPerPipeline: 8,
		MaxDynamicStorageBuffersPerPipeline: 4,
		MaxSampledTexturesPerShaderStage:    16,
		MaxSamplersPerShaderStage:           16,
		MaxStorageBuffersPerShaderStage:     8,
		MaxStorageTexturesPerShaderStage:    4,
		MaxUniformBuffersPerShaderStage:     12,
		MaxUniformBufferBindingSize:         65536,
		MaxStorageBufferBindingSize:         128 * 1024 * 1024,
		MinUniformBufferOffsetAlignment:     256,
		MinStorageBufferOffsetAlignment:     256,
		MaxVertexBuffers:                    8,
		MaxBufferSize:                       256 * 1024 * 1024,
		MaxVertexAttributes:                 16,
		MaxVertexBufferArrayStride:          2048,
		MaxInterStageShaderVariables:        16,
		MaxColorAttachments:                 8,
		MaxColorAttachmentBytesPerSample:    32,
		MaxComputeWorkgroupStorageSize:      16384,
		MaxComputeInvocationsPerWorkgroup:   256,
		MaxComputeWorkgroupSizeX:            256,
		MaxComputeWorkgroupSizeY:            256,
		MaxComputeWorkgroupSizeZ:            64,
		MaxComputeWorkgroupsPerDimension:    65535,
	}
}

// Describe formats adapter name, backend, and driver info for error messages.
func Describe(info AdapterInfo) string {
	// Join non-empty driver fields cleanly.
	var parts []string
	if s := strings.TrimSpace(info.Driver); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(info.DriverInfo); s != "" {
		parts = append(parts, s)
	}
	if len(parts) == 0 {
		return fmt.Sprintf("%s, %s", info.Name, info.Backend)
	}
	return fmt.Sprintf("%s, %s, driver %s", info.Name, info.Backend, strings.Join(parts, " "))
}

// WebGPUName converts a snake_case limit name such as max_texture_dimension_2d
// into WebGPU camelCase (maxTextureDimension2D).
func WebGPUName(name string) string {
	// Capitalize each segment after the first, uppercasing segments starting with a digit.
	parts := strings.Split(name, "_")
	var b strings.Builder
	for i, part := range parts {
		if part == "" {
			continue
		}
		if i == 0 {
			b.WriteByte(part[0])
		} else {
			b.WriteString(strings.ToUpper(part[:1]))
		}
		rest := part[1:]
		if part[0] >= '0' && part[0] <= '9' {
			b.WriteString(strings.ToUpper(rest))
		} else {
			b.WriteString(rest)
		}
	}
	return b.String()
}

// Under checks whether has satisfies all required limits, returning a comma-separated
// diagnostic string of any limits that fall short, or "" if all limits are met.
func Under(required, has Limits) string {
	// Check each upper-bound and lower-bound limit in canonical order.
	var low []string
	checkMax := func(name string, want, got uint64) {
		if got < want {
			low = append(low, fmt.Sprintf("%s %d (needs %d)", WebGPUName(name), got, want))
		}
	}
	checkMin := func(name string, want, got uint64) {
		if got > want {
			low = append(low, fmt.Sprintf("%s %d (needs %d or less)", WebGPUName(name), got, want))
		}
	}

	// Compare each limit with what the device has, taking the two alignment limits
	// as upper bounds and the rest as lower bounds.
	entries := []struct {
		name      string
		want, got uint64
		isMin     bool
	}{
		{"max_texture_dimension_1d", uint64(required.MaxTextureDimension1D), uint64(has.MaxTextureDimension1D), false},
		{"max_texture_dimension_2d", uint64(required.MaxTextureDimension2D), uint64(has.MaxTextureDimension2D), false},
		{"max_texture_dimension_3d", uint64(required.MaxTextureDimension3D), uint64(has.MaxTextureDimension3D), false},
		{"max_texture_array_layers", uint64(required.MaxTextureArrayLayers), uint64(has.MaxTextureArrayLayers), false},
		{"max_bind_groups", uint64(required.MaxBindGroups), uint64(has.MaxBindGroups), false},
		{"max_bindings_per_bind_group", uint64(required.MaxBindingsPerBindGroup), uint64(has.MaxBindingsPerBindGroup), false},
		{"max_dynamic_uniform_buffers_per_pipeline_layout", uint64(required.MaxDynamicUniformBuffersPerPipeline), uint64(has.MaxDynamicUniformBuffersPerPipeline), false},
		{"max_dynamic_storage_buffers_per_pipeline_layout", uint64(required.MaxDynamicStorageBuffersPerPipeline), uint64(has.MaxDynamicStorageBuffersPerPipeline), false},
		{"max_sampled_textures_per_shader_stage", uint64(required.MaxSampledTexturesPerShaderStage), uint64(has.MaxSampledTexturesPerShaderStage), false},
		{"max_samplers_per_shader_stage", uint64(required.MaxSamplersPerShaderStage), uint64(has.MaxSamplersPerShaderStage), false},
		{"max_storage_buffers_per_shader_stage", uint64(required.MaxStorageBuffersPerShaderStage), uint64(has.MaxStorageBuffersPerShaderStage), false},
		{"max_storage_textures_per_shader_stage", uint64(required.MaxStorageTexturesPerShaderStage), uint64(has.MaxStorageTexturesPerShaderStage), false},
		{"max_uniform_buffers_per_shader_stage", uint64(required.MaxUniformBuffersPerShaderStage), uint64(has.MaxUniformBuffersPerShaderStage), false},
		{"max_uniform_buffer_binding_size", uint64(required.MaxUniformBufferBindingSize), uint64(has.MaxUniformBufferBindingSize), false},
		{"max_storage_buffer_binding_size", uint64(required.MaxStorageBufferBindingSize), uint64(has.MaxStorageBufferBindingSize), false},
		{"min_uniform_buffer_offset_alignment", uint64(required.MinUniformBufferOffsetAlignment), uint64(has.MinUniformBufferOffsetAlignment), true},
		{"min_storage_buffer_offset_alignment", uint64(required.MinStorageBufferOffsetAlignment), uint64(has.MinStorageBufferOffsetAlignment), true},
		{"max_vertex_buffers", uint64(required.MaxVertexBuffers), uint64(has.MaxVertexBuffers), false},
		{"max_buffer_size", required.MaxBufferSize, has.MaxBufferSize, false},
		{"max_vertex_attributes", uint64(required.MaxVertexAttributes), uint64(has.MaxVertexAttributes), false},
		{"max_vertex_buffer_array_stride", uint64(required.MaxVertexBufferArrayStride), uint64(has.MaxVertexBufferArrayStride), false},
		{"max_inter_stage_shader_variables", uint64(required.MaxInterStageShaderVariables), uint64(has.MaxInterStageShaderVariables), false},
		{"max_color_attachments", uint64(required.MaxColorAttachments), uint64(has.MaxColorAttachments), false},
		{"max_color_attachment_bytes_per_sample", uint64(required.MaxColorAttachmentBytesPerSample), uint64(has.MaxColorAttachmentBytesPerSample), false},
		{"max_compute_workgroup_storage_size", uint64(required.MaxComputeWorkgroupStorageSize), uint64(has.MaxComputeWorkgroupStorageSize), false},
		{"max_compute_invocations_per_workgroup", uint64(required.MaxComputeInvocationsPerWorkgroup), uint64(has.MaxComputeInvocationsPerWorkgroup), false},
		{"max_compute_workgroup_size_x", uint64(required.MaxComputeWorkgroupSizeX), uint64(has.MaxComputeWorkgroupSizeX), false},
		{"max_compute_workgroup_size_y", uint64(required.MaxComputeWorkgroupSizeY), uint64(has.MaxComputeWorkgroupSizeY), false},
		{"max_compute_workgroup_size_z", uint64(required.MaxComputeWorkgroupSizeZ), uint64(has.MaxComputeWorkgroupSizeZ), false},
		{"max_compute_workgroups_per_dimension", uint64(required.MaxComputeWorkgroupsPerDimension), uint64(has.MaxComputeWorkgroupsPerDimension), false},
	}
	for _, e := range entries {
		if e.isMin {
			checkMin(e.name, e.want, e.got)
		} else {
			checkMax(e.name, e.want, e.got)
		}
	}

	return strings.Join(low, ", ")
}

type devState uint8

const (
	stateIdle devState = iota
	stateMaking
	stateReady
	stateUnavailable
)

var defaultManager = NewManager(nil)

// Format returns the preferred canvas texture format for the current platform.
func Format() (string, error) {
	switch runtime.GOOS {
	case "darwin", "ios":
		return "bgra8unorm", nil
	case "linux", "android":
		return "rgba8unorm", nil
	default:
		return "", errors.New("no GPU backend on this platform")
	}
}

func defaultFactory(generation uint64) (*Dev, error) {
	// Construct a platform-appropriate device descriptor with spec limits.
	start := time.Now()
	fmtName, err := Format()
	if err != nil {
		return nil, err
	}
	backend := BackendVulkan
	if fmtName == "bgra8unorm" {
		backend = BackendMetal
	}
	return &Dev{
		Adapter:    "default",
		Backend:    backend,
		Format:     fmtName,
		Generation: generation,
		Limits:     DeviceLimits(),
		MadeMs:     float64(time.Since(start).Microseconds()) / 1000.0,
	}, nil
}

// WatchSubmits creates a Watch for work submitted on dev while the submission lock is held.
func WatchSubmits(dev *Dev) *Watch {
	w := &Watch{started: time.Now()}
	if dev == nil || dev.IsLost() {
		w.Complete()
	}
	return w
}

// Package-level helpers delegating to the default process-wide Manager.

// Prepare starts making the default shared GPU device asynchronously.
func Prepare() { defaultManager.Prepare() }

// Ready returns the default shared GPU device if ready.
func Ready() (*Dev, error, bool) { return defaultManager.Ready() }

// Get returns the default shared GPU device, waiting for creation if needed.
func Get() (*Dev, error) { return defaultManager.Get() }

// Current returns the default shared GPU device if ready, without waiting.
func Current() *Dev { return defaultManager.Current() }

// Submits locks the default shared submission mutex and returns its unlock function.
func Submits() func() { return defaultManager.Submits() }
