package local

import "isrvd/pkgs/prometheus"

// MetricsText 把主机监控数据渲染为指标文本格式。
// 累计量为 counter（_total 后缀），其余为 gauge。
func (h *HostStat) MetricsText() []byte {
	var w prometheus.Writer
	if h == nil {
		return nil
	}
	one := func(v float64) prometheus.Row { return prometheus.Row{Value: v} }

	if sys := h.System; sys != nil {
		if s := sys.SummaryStat; s != nil {
			w.Write("gauge", "isrvd_host_uptime_seconds", "Host uptime in seconds.", one(float64(s.Uptime)))
			w.Write("gauge", "isrvd_host_cpu_usage_percent", "Average CPU usage in percent (0-100).", one(max(hostCPUPercent(s.CpuPercent), 0)))
			w.Write("gauge", "isrvd_host_memory_total_bytes", "Total physical memory in bytes.", one(float64(s.MemoryTotal)))
			w.Write("gauge", "isrvd_host_memory_used_bytes", "Used physical memory in bytes.", one(float64(s.MemoryUsed)))
		}
		w.Write("gauge", "isrvd_host_swap_total_bytes", "Total swap in bytes.", one(float64(sys.SwapTotal)))
		w.Write("gauge", "isrvd_host_swap_used_bytes", "Used swap in bytes.", one(float64(sys.SwapUsed)))

		var size, used, rx, tx []prometheus.Row
		for _, p := range sys.DiskPartition {
			l := []string{"device", p.Device, "mountpoint", p.Mountpoint, "fstype", p.Fstype}
			size = append(size, prometheus.Row{Labels: l, Value: float64(p.Total)})
			used = append(used, prometheus.Row{Labels: l, Value: float64(p.Used)})
		}
		for _, n := range sys.NetInterface {
			l := []string{"interface", n.Name}
			rx = append(rx, prometheus.Row{Labels: l, Value: float64(n.BytesRecv)})
			tx = append(tx, prometheus.Row{Labels: l, Value: float64(n.BytesSent)})
		}
		w.Write("gauge", "isrvd_host_filesystem_size_bytes", "Filesystem size in bytes.", size...)
		w.Write("gauge", "isrvd_host_filesystem_used_bytes", "Filesystem used space in bytes.", used...)
		w.Write("counter", "isrvd_host_network_receive_bytes_total", "Bytes received by the network interface.", rx...)
		w.Write("counter", "isrvd_host_network_transmit_bytes_total", "Bytes sent by the network interface.", tx...)
	}

	var rd, wr []prometheus.Row
	for _, d := range h.DiskIO {
		if d != nil {
			l := []string{"device", d.Name}
			rd = append(rd, prometheus.Row{Labels: l, Value: float64(d.ReadBytes)})
			wr = append(wr, prometheus.Row{Labels: l, Value: float64(d.WriteBytes)})
		}
	}
	w.Write("counter", "isrvd_host_disk_read_bytes_total", "Bytes read from the disk.", rd...)
	w.Write("counter", "isrvd_host_disk_written_bytes_total", "Bytes written to the disk.", wr...)

	var util, memUsed, memTotal, temp []prometheus.Row
	for _, g := range h.GPU {
		if g != nil {
			l := []string{"gpu", g.DeviceKey, "name", g.Name}
			util = append(util, prometheus.Row{Labels: l, Value: g.Utilization})
			memUsed = append(memUsed, prometheus.Row{Labels: l, Value: float64(g.MemoryUsed)})
			memTotal = append(memTotal, prometheus.Row{Labels: l, Value: float64(g.MemoryTotal)})
			temp = append(temp, prometheus.Row{Labels: l, Value: float64(g.Temperature)})
		}
	}
	w.Write("gauge", "isrvd_host_gpu_utilization_percent", "GPU utilization in percent (0-100).", util...)
	w.Write("gauge", "isrvd_host_gpu_memory_used_bytes", "GPU memory in use in bytes.", memUsed...)
	w.Write("gauge", "isrvd_host_gpu_memory_total_bytes", "Total GPU memory in bytes.", memTotal...)
	w.Write("gauge", "isrvd_host_gpu_temperature_celsius", "GPU temperature in degrees Celsius.", temp...)

	if g := h.Go; g != nil {
		w.Write("gauge", "isrvd_go_goroutines", "Number of goroutines of the isrvd process.", one(float64(g.NumGoroutine)))
		if g.GoMemoryStat != nil {
			w.Write("gauge", "isrvd_go_memory_alloc_bytes", "Bytes of allocated heap objects in the isrvd process.", one(float64(g.HeapAlloc)))
		}
	}
	return w.Bytes()
}
