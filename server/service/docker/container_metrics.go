package docker

import (
	"context"
	"strings"

	"isrvd/pkgs/docker"
	"isrvd/pkgs/prometheus"
)

// ContainerMetricsText 只转换已保存的样本，不访问 Docker。
func ContainerMetricsText(ctx context.Context, records []ContainerSample) ([]byte, error) {
	var w prometheus.Writer
	var info, ts, cpu, memUsed, memLimit, rx, tx, rd, wr, pids []prometheus.Row
	for _, record := range records {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		v := record.Data
		name := strings.TrimPrefix(v.Name, "/")
		if name == "" {
			name = docker.ShortID(record.ContainerID)
		}
		l := []string{"name", name, "id", record.ContainerID}
		info = append(info, prometheus.Row{Labels: l, Value: 1})
		ts = append(ts, prometheus.Row{Labels: l, Value: float64(record.Ts)})
		memUsed = append(memUsed, prometheus.Row{Labels: l, Value: float64(docker.ContainerMemoryUsage(v.MemoryStats))})
		memLimit = append(memLimit, prometheus.Row{Labels: l, Value: float64(v.MemoryStats.Limit)})
		var rxBytes, txBytes, readBytes, writeBytes uint64
		for _, net := range v.Networks {
			rxBytes += net.RxBytes
			txBytes += net.TxBytes
		}
		for _, block := range v.BlkioStats.IoServiceBytesRecursive {
			switch strings.ToLower(block.Op) {
			case "read":
				readBytes += block.Value
			case "write":
				writeBytes += block.Value
			}
		}
		rx = append(rx, prometheus.Row{Labels: l, Value: float64(rxBytes)})
		tx = append(tx, prometheus.Row{Labels: l, Value: float64(txBytes)})
		rd = append(rd, prometheus.Row{Labels: l, Value: float64(readBytes)})
		wr = append(wr, prometheus.Row{Labels: l, Value: float64(writeBytes)})
		pids = append(pids, prometheus.Row{Labels: l, Value: float64(v.PidsStats.Current)})
		cpu = append(cpu, prometheus.Row{Labels: l, Value: float64(v.CPUStats.CPUUsage.TotalUsage) / 1e9})
	}
	w.Write("gauge", "isrvd_container_info", "Last recorded container information; the value is always 1.", info...)
	w.Write("gauge", "isrvd_container_last_collect_timestamp_seconds", "Unix time of the last saved record of the container.", ts...)
	w.Write("counter", "isrvd_container_cpu_usage_seconds_total", "Cumulative CPU time consumed by the container in seconds.", cpu...)
	w.Write("gauge", "isrvd_container_memory_usage_bytes", "Container memory working set in bytes (usage minus inactive file cache).", memUsed...)
	w.Write("gauge", "isrvd_container_memory_limit_bytes", "Container memory limit in bytes.", memLimit...)
	w.Write("counter", "isrvd_container_network_receive_bytes_total", "Bytes received by the container across all interfaces.", rx...)
	w.Write("counter", "isrvd_container_network_transmit_bytes_total", "Bytes sent by the container across all interfaces.", tx...)
	w.Write("counter", "isrvd_container_disk_read_bytes_total", "Bytes read from block devices by the container.", rd...)
	w.Write("counter", "isrvd_container_disk_written_bytes_total", "Bytes written to block devices by the container.", wr...)
	w.Write("gauge", "isrvd_container_pids", "Number of processes in the container.", pids...)
	return w.Bytes(), nil
}
