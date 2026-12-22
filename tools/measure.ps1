#requires -Version 7.4
# Short Windows x64 working-set check. Only the specified app's own new
# window is moved off screen. No global input, process trimming or forced GC.
param(
    [Parameter(Mandatory)][string]$Music,
    [switch]$IncludeIdle,
    [string[]]$Binary = @("$PSScriptRoot/../build/MeikoTag.exe")
)
$ErrorActionPreference='Stop'
$musicPath=(Resolve-Path -LiteralPath $Music).Path
if (-not ('MeikoMeasure' -as [type])) {
Add-Type -TypeDefinition @'
using System;
using System.Text;
using System.Runtime.InteropServices;
public static class MeikoMeasure {
    delegate bool Each(IntPtr h,IntPtr data);
    [DllImport("user32.dll")] static extern bool EnumWindows(Each callback,IntPtr data);
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h,out uint pid);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetWindowText(IntPtr h,StringBuilder buf,int size);
    [DllImport("user32.dll")] static extern bool PostMessage(IntPtr h,uint msg,IntPtr w,IntPtr l);
    [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
    [DllImport("user32.dll")] static extern bool SetWindowPos(IntPtr h,IntPtr after,int x,int y,int w,int ht,uint flags);
    [DllImport("user32.dll")] static extern bool ShowWindow(IntPtr h,int command);
    [DllImport("user32.dll")] static extern bool RedrawWindow(IntPtr h,IntPtr rect,IntPtr region,uint flags);
    [DllImport("user32.dll")] static extern uint GetDpiForWindow(IntPtr h);
    [DllImport("user32.dll")] static extern bool GetClientRect(IntPtr h,out Rect bounds);
    [DllImport("user32.dll")] static extern IntPtr SetThreadDpiAwarenessContext(IntPtr context);
    [StructLayout(LayoutKind.Sequential)]
    struct Rect { public int left,top,right,bottom; }
    public static string Display(IntPtr h) {
        IntPtr previous=SetThreadDpiAwarenessContext(new IntPtr(-4));
        try {
            Rect r;
            if(!GetClientRect(h,out r))return "Window size unavailable";
            uint dpi=GetDpiForWindow(h);
            return String.Format("Client {0} x {1} px, {2} DPI ({3:F0}%)",r.right-r.left,r.bottom-r.top,dpi,100.0*dpi/96);
        } finally {
            if(previous!=IntPtr.Zero)SetThreadDpiAwarenessContext(previous);
        }
    }
    [StructLayout(LayoutKind.Sequential)]
    struct Memory {
        public uint cb,fault;
        public ulong peak,ws,pagePool,pg,nonpage,np,pageFile,peakPage,priv,privateWS,shared;
    }
    [DllImport("psapi.dll")] static extern bool GetProcessMemoryInfo(IntPtr process,ref Memory m,uint size);
    public static IntPtr Find(int id) {
        IntPtr own=IntPtr.Zero;
        EnumWindows((h,d)=>{
            uint pid;
            GetWindowThreadProcessId(h,out pid);
            if(pid!=id)return true;
            var s=new StringBuilder(64);
            GetWindowText(h,s,s.Capacity);
            if(!s.ToString().Equals("MeikoTag",StringComparison.OrdinalIgnoreCase))return true;
            own=h;
            return false;
        },IntPtr.Zero);
        return own;
    }
    public static bool Paint(IntPtr own) {
        if(!IsWindowVisible(own)){
            if(!SetWindowPos(own,IntPtr.Zero,-22000,-22000,0,0,0x215))return false;
            ShowWindow(own,4); // SW_SHOWNOACTIVATE
        }
        RedrawWindow(own,IntPtr.Zero,IntPtr.Zero,0x181);
        return IsWindowVisible(own);
    }
    public static void Close(IntPtr h){PostMessage(h,16,IntPtr.Zero,IntPtr.Zero);}
    public static string Stats(IntPtr p) {
        Memory m=new Memory();
        m.cb=(uint)Marshal.SizeOf<Memory>();
        if(!GetProcessMemoryInfo(p,ref m,m.cb))throw new Exception("GetProcessMemoryInfo");
        return String.Format("{0,9:F1} {1,9:F1} {2,10:F1} {3,10:F1}",m.ws/1048576d,m.peak/1048576d,m.privateWS/1048576d,m.priv/1048576d);
    }
}
'@
}
foreach ($bin in $Binary) {
    $exe=(Resolve-Path -LiteralPath $bin).Path
    $dir=[IO.Directory]::CreateDirectory((Join-Path $PSScriptRoot ('../scratch/perf-'+[Guid]::NewGuid().ToString('N')))).FullName
    $db=Join-Path $dir 'index.sqlite'
    $p=Start-Process -FilePath $exe -ArgumentList "-library `"$db`" `"$musicPath`"" -PassThru -WindowStyle Hidden -Environment @{APPDATA=$dir;LOCALAPPDATA=$dir}
    $watch=[Diagnostics.Stopwatch]::StartNew()
    $main=[IntPtr]::Zero
    $painted=$false
    try {
        "$($p.ProcessName), $([IO.Path]::GetFileName($musicPath)), MiB"
        '    ms        WS      Peak Private_WS     Commit'
        $times=140,260,450,880,1150,1450,2890
        if ($IncludeIdle) { $times+=3550,4650,5240 }
        foreach ($t in $times) {
            $delay=$t-[int]$watch.ElapsedMilliseconds
            if ($delay -gt 0) { [Threading.Thread]::Sleep($delay) }
            if ($p.HasExited){ throw "Exited early with $($p.ExitCode)" }
            if ($main -eq 0) { $main=[MeikoMeasure]::Find($p.Id) }
            if ($main -ne 0 -and ($t -le 450 -or !$painted)) { $painted=[MeikoMeasure]::Paint($main) }
            '{0,6} {1}' -f $watch.ElapsedMilliseconds,[MeikoMeasure]::Stats($p.Handle)
        }
        if ($main -eq 0) { throw "No window for the measured process" }
        if (!$painted) { throw "The window was never shown for measurement" }
        [MeikoMeasure]::Display($main)
        $p.Refresh()
        ($p.Modules.ModuleName | Where-Object {$_ -match '\.ime$|^d3d11\.dll$'}) -join ' '
    } finally {
        if (!$p.HasExited -and $p.Path -eq $exe) {
            $h=[MeikoMeasure]::Find($p.Id)
            if ($h -ne 0) { [MeikoMeasure]::Close($h) }
            if (!$p.WaitForExit(1500)) { Write-Warning "Application $($p.Id) is still open." }
        }
        $p.Dispose()
    }
}
