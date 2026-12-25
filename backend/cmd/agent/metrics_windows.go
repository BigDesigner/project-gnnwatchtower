//go:build windows

package main

import (
	"encoding/binary"
	"syscall"
	"time"
	"unsafe"
)

var (
	modkernel32              = syscall.NewLazyDLL("kernel32.dll")
	procGlobalMemoryStatusEx = modkernel32.NewProc("GlobalMemoryStatusEx")
	procGetSystemTimes       = modkernel32.NewProc("GetSystemTimes")
	procGetDiskFreeSpaceExW  = modkernel32.NewProc("GetDiskFreeSpaceExW")
	procGetLogicalDrives     = modkernel32.NewProc("GetLogicalDrives")
	procGetDriveTypeW        = modkernel32.NewProc("GetDriveTypeW")

	modiphlpapi      = syscall.NewLazyDLL("iphlpapi.dll")
	procGetIfTable   = modiphlpapi.NewProc("GetIfTable")
	procGetIfTable2  = modiphlpapi.NewProc("GetIfTable2")
	procFreeMibTable = modiphlpapi.NewProc("FreeMibTable")
)

type winGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// mibIfRow2 matches Windows SDK MIB_IF_ROW2 (1352 bytes on amd64) for 64-bit network counters.
type mibIfRow2 struct {
	InterfaceLuid               uint64
	InterfaceIndex              uint32
	InterfaceGuid               winGUID
	Alias                       [257]uint16
	Description                 [257]uint16
	PhysicalAddressLength       uint32
	PhysicalAddress             [32]byte
	PermanentPhysicalAddress    [32]byte
	Mtu                         uint32
	Type                        uint32
	TunnelType                  uint32
	MediaType                   uint32
	PhysicalMediumType          uint32
	AccessType                  uint32
	DirectionType               uint32
	InterfaceAndOperStatusFlags byte
	_                           [3]byte
	OperStatus                  uint32
	AdminStatus                 uint32
	MediaConnectState           uint32
	NetworkGuid                 winGUID
	ConnectionType              uint32
	_                           uint32
	TransmitLinkSpeed           uint64
	ReceiveLinkSpeed            uint64
	InOctets                    uint64
	InUcastPkts                 uint64
	InNUcastPkts                uint64
	InDiscards                  uint64
	InErrors                    uint64
	InUnknownProtos             uint64
	InUcastOctets               uint64
	InMulticastOctets           uint64
	InBroadcastOctets           uint64
	OutOctets                   uint64
	OutUcastPkts                uint64
	OutNUcastPkts               uint64
	OutDiscards                 uint64
	OutErrors                   uint64
	OutUcastOctets              uint64
	OutMulticastOctets          uint64
	OutBroadcastOctets          uint64
	OutQLen                     uint64
}

type memoryStatusEx struct {
	cbSize                  uint32
	dwMemoryLoad            uint32
	ullTotalPhys            uint64
	ullAvailPhys            uint64
	ullTotalPageFile        uint64
	ullAvailPageFile        uint64
	ullTotalVirtual         uint64
	ullAvailVirtual         uint64
	ullAvailExtendedVirtual uint64
}

type filetime struct {
	dwLowDateTime  uint32
	dwHighDateTime uint32
}

var prevIdleTime uint64
var prevKernelTime uint64
var prevUserTime uint64

var prevWinNetRx uint64
var prevWinNetTx uint64
var prevWinNetTime time.Time

func filetimeToUint64(ft filetime) uint64 {
	return (uint64(ft.dwHighDateTime) << 32) | uint64(ft.dwLowDateTime)
}

func getSystemMetrics() systemMetrics {
	var m systemMetrics
	// 1. Real Windows RAM via GlobalMemoryStatusEx
	var mem memoryStatusEx
	mem.cbSize = uint32(unsafe.Sizeof(mem))
	ret, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&mem)))
	if ret != 0 {
		m.RAMUsagePct = measuredPct(float64(mem.dwMemoryLoad))
	}

	// 2. Real Windows CPU via GetSystemTimes
	if prevKernelTime == 0 {
		var it, kt, ut filetime
		if ret, _, _ := procGetSystemTimes.Call(
			uintptr(unsafe.Pointer(&it)),
			uintptr(unsafe.Pointer(&kt)),
			uintptr(unsafe.Pointer(&ut)),
		); ret != 0 {
			prevIdleTime = filetimeToUint64(it)
			prevKernelTime = filetimeToUint64(kt)
			prevUserTime = filetimeToUint64(ut)
			time.Sleep(100 * time.Millisecond)
		}
	}

	var idleTime, kernelTime, userTime filetime
	ret, _, _ = procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idleTime)),
		uintptr(unsafe.Pointer(&kernelTime)),
		uintptr(unsafe.Pointer(&userTime)),
	)
	if ret != 0 {
		idle := filetimeToUint64(idleTime)
		kernel := filetimeToUint64(kernelTime)
		user := filetimeToUint64(userTime)

		if prevKernelTime > 0 {
			diffIdle := idle - prevIdleTime
			diffKernel := kernel - prevKernelTime
			diffUser := user - prevUserTime
			diffTotal := diffKernel + diffUser

			if diffTotal > 0 {
				m.CPUUsagePct = measuredPct((1 - float64(diffIdle)/float64(diffTotal)) * 100)
			}
		}
		prevIdleTime = idle
		prevKernelTime = kernel
		prevUserTime = user
	}

	// 3. Fixed drives; C: (or the first fixed drive) is the headline value.
	m.Disks = getWindowsDisks()
	for i := range m.Disks {
		if i == 0 || m.Disks[i].Mount == "C:\\" {
			m.DiskUsagePct = &m.Disks[i].UsedPct
		}
	}

	// 4. Real Windows Network I/O via GetIfTable
	m.NetRxKBps, m.NetTxKBps = getWindowsNetwork()

	// Temperature has no unprivileged Windows source and stays unmeasured.
	return m
}

// getWindowsDisks measures every fixed drive letter; removable and network drives are skipped.
func getWindowsDisks() []diskUsage {
	mask, _, _ := procGetLogicalDrives.Call()
	var disks []diskUsage
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		mount := string(rune('A'+i)) + ":\\"
		root, err := syscall.UTF16PtrFromString(mount)
		if err != nil {
			continue
		}
		const driveFixed = 3
		if kind, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(root))); kind != driveFixed {
			continue
		}
		var available, total, free uint64
		ret, _, _ := procGetDiskFreeSpaceExW.Call(
			uintptr(unsafe.Pointer(root)),
			uintptr(unsafe.Pointer(&available)),
			uintptr(unsafe.Pointer(&total)),
			uintptr(unsafe.Pointer(&free)),
		)
		if ret != 0 && total > 0 && free <= total {
			disks = append(disks, diskUsage{Mount: mount, UsedPct: *measuredPct(float64(total-free) / float64(total) * 100), TotalBytes: total})
		}
	}
	return disks
}

func getWindowsNetwork() (rxKBps, txKBps *float64) {
	totalRx, totalTx, ok := readWindowsNetOctets64()
	if !ok {
		totalRx, totalTx, ok = readWindowsNetOctets32()
		if !ok {
			return nil, nil
		}
	}

	now := time.Now()
	if !prevWinNetTime.IsZero() {
		seconds := now.Sub(prevWinNetTime).Seconds()
		rxKBps, txKBps = counterRate(totalRx, prevWinNetRx, seconds), counterRate(totalTx, prevWinNetTx, seconds)
	}

	prevWinNetRx = totalRx
	prevWinNetTx = totalTx
	prevWinNetTime = now
	return rxKBps, txKBps
}

type mibIfTable2 struct {
	NumEntries uint32
	_          uint32
	Table      [1]mibIfRow2
}

func readWindowsNetOctets64() (uint64, uint64, bool) {
	if procGetIfTable2.Find() != nil || procFreeMibTable.Find() != nil {
		return 0, 0, false
	}
	var table *mibIfTable2
	ret, _, _ := procGetIfTable2.Call(uintptr(unsafe.Pointer(&table)))
	if ret != 0 || table == nil {
		return 0, 0, false
	}
	defer procFreeMibTable.Call(uintptr(unsafe.Pointer(table)))

	if table.NumEntries == 0 {
		return 0, 0, true
	}
	rows := unsafe.Slice(&table.Table[0], table.NumEntries)
	var totalRx, totalTx uint64

	for i := range rows {
		row := &rows[i]
		// Skip loopback (24), tunnel (131), filter/MUX virtual layers (bit 1 = 0x02), and non-operational interfaces
		if row.Type == 24 || row.Type == 131 || (row.InterfaceAndOperStatusFlags&0x02) != 0 || row.OperStatus != 1 {
			continue
		}
		totalRx += row.InOctets
		totalTx += row.OutOctets
	}
	return totalRx, totalTx, true
}

func readWindowsNetOctets32() (uint64, uint64, bool) {
	var size uint32
	procGetIfTable.Call(0, uintptr(unsafe.Pointer(&size)), 0)
	if size == 0 {
		return 0, 0, false
	}

	buf := make([]byte, size)
	ret, _, _ := procGetIfTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0)
	if ret != 0 || len(buf) < 4 {
		return 0, 0, false
	}

	numEntries := binary.LittleEndian.Uint32(buf[0:4])
	const rowSize = 860
	var totalRx, totalTx uint64

	for i := uint32(0); i < numEntries; i++ {
		offset := 4 + int(i)*rowSize
		if offset+580 > len(buf) {
			break
		}
		// MIB_IFROW exact offsets: wszName[256]=0..511, dwIndex=512, dwType=516, dwInOctets=552, dwOutOctets=576
		ifType := binary.LittleEndian.Uint32(buf[offset+516 : offset+520])
		if ifType == 24 { // Loopback
			continue
		}
		inOctets := uint64(binary.LittleEndian.Uint32(buf[offset+552 : offset+556]))
		outOctets := uint64(binary.LittleEndian.Uint32(buf[offset+576 : offset+580]))
		totalRx += inOctets
		totalTx += outOctets
	}
	return totalRx, totalTx, true
}
