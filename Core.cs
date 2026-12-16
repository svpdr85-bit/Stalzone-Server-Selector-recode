using Microsoft.Win32;
using System.Buffers.Binary;
using System.Collections.ObjectModel;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Net;
using System.Net.Http;
using System.Net.Sockets;
using System.Runtime.CompilerServices;
using System.Security.Cryptography;
using System.Text.Json;
using System.Text.Json.Serialization;

namespace StalzoneServerSelector;

public static class AppPaths
{
    public static string ConfigDirectory =>
        Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ApplicationData), "StalzoneTunnelSwitcher");
    public static string SettingsFile => Path.Combine(ConfigDirectory, "overrides.json");

    static AppPaths() => Directory.CreateDirectory(ConfigDirectory);
}

public static class TunnelRegions
{
    public static readonly string[] All = ["ru", "eu", "na", "sea", "nea"];
    public static string Label(string region) => region.ToUpperInvariant();
}

public sealed class TunnelEndpoint
{
    [JsonPropertyName("name")] public string Name { get; set; } = "";
    [JsonPropertyName("address")] public string Address { get; set; } = "";
}

public sealed class TunnelPool
{
    [JsonPropertyName("name")] public string Name { get; set; } = "";
    [JsonPropertyName("tunnels")] public List<TunnelEndpoint> Tunnels { get; set; } = [];
}

public sealed class TunnelCatalog
{
    [JsonPropertyName("mode")] public string Mode { get; set; } = "";
    [JsonPropertyName("pools")] public List<TunnelPool> Pools { get; set; } = [];
    [JsonPropertyName("clientToTunnelRttWeight")] public double ClientToTunnelRttWeight { get; set; } = 1.0;
}

public sealed class TunnelRow : INotifyPropertyChanged
{
    public string Region { get; init; } = "";
    public string Pool { get; init; } = "";
    public string Name { get; init; } = "";
    public string Address { get; init; } = "";
    public bool LimitReached { get; set; }
    public ProbeMetrics? Metrics { get; private set; }
    bool _selected;
    bool _isBlocked;

    public bool IsBlocked { get => _isBlocked; set { if (_isBlocked == value) return; _isBlocked = value; OnChanged(); OnChanged(nameof(StateText)); } }

    public bool Selected
    {
        get => _selected;
        set { if (_selected == value) return; _selected = value; OnChanged(); }
    }

    public string ClientText => Metrics is null ? "—" : $"{Metrics.ClientRtt:0.0}";
    public string ServerText => Metrics is null ? "—" : $"{Metrics.ServerRtt:0.0}";
    // Итоговый RTT — среднее client RTT + backend RTT, независимо от выбранного критерия ранжирования.
    public string TotalPingText => Metrics is null || Metrics.Successes == 0 ? "—" : $"{Metrics.ClientRtt + Metrics.ServerRtt:0.0}";
    public string MedianText => Metrics is null ? "—" : $"{Metrics.Median:0.0}";
    public string P90Text => Metrics is null ? "—" : $"{Metrics.P90:0.0}";
    public string LossText => Metrics is null ? "—" : $"{Metrics.LossRate * 100:0.#}%";
    public string ScoreText => Metrics is null || Metrics.Successes == 0 || !double.IsFinite(Metrics.Score) ? "—" : Metrics.Score.ToString("0.0");
    public string StateText => IsBlocked ? "Заблокирован" : Metrics is null ? "Не проверен" : Metrics.Successes == 0 ? "Нет ответа" :
        LimitReached ? "Лимит узла" : $"{Metrics.Successes}/{Metrics.Samples} ответов";

    public void SetMetrics(ProbeMetrics metrics, bool limited)
    {
        Metrics = metrics;
        LimitReached = limited;
        OnChanged(string.Empty);
    }

    public event PropertyChangedEventHandler? PropertyChanged;
    void OnChanged([CallerMemberName] string? name = null) =>
        PropertyChanged?.Invoke(this, new PropertyChangedEventArgs(name));
}

public sealed record ProbeSample(bool Success, double ClientMs, double ServerMs, bool LimitReached);
public sealed record ProbeMetrics(
    int Samples, int Successes, double LossRate,
    double ClientRtt, double ServerRtt, double Median, double P90,
    double Max, double Jitter, double Score);

public static class TunnelCatalogClient
{
    const string Login = "EXBO-Community";
    const int MaxBytes = 1 << 20;
    static readonly Dictionary<string, string[]> Sources = new(StringComparer.OrdinalIgnoreCase)
    {
        ["eu"] = ["https://backend-eu.stalzone.com/address_list", "https://backend-eu.stalzone.net/address_list"],
        ["na"] = ["https://backend-na.stalzone.com/address_list", "https://backend-na.stalzone.net/address_list"],
        ["sea"] = ["https://backend-sea.stalzone.com/address_list", "https://backend-sea.stalzone.net/address_list"],
        ["nea"] = ["https://backend-nea.stalzone.com/address_list", "https://backend-nea.stalzone.net/address_list"],
        ["ru"] = ["https://backend.stalzone.net/address_list", "https://backend.stalzone.com/address_list", "https://backend.stalcraftx.ru/address_list"]
    };

    static readonly HttpClient Client = new(new HttpClientHandler { AllowAutoRedirect = false })
    { Timeout = TimeSpan.FromSeconds(3) };

    public static async Task<TunnelCatalog> FetchAsync(string region, CancellationToken ct)
    {
        if (!Sources.TryGetValue(region, out var sources)) throw new InvalidOperationException("Неизвестный регион.");
        var errors = new List<string>();
        foreach (var source in sources)
        {
            ct.ThrowIfCancellationRequested();
            try
            {
                var uri = new UriBuilder(source);
                uri.Query = "login=" + Uri.EscapeDataString(Login);
                using var req = new HttpRequestMessage(HttpMethod.Get, uri.Uri);
                req.Headers.Accept.ParseAdd("application/json");
                using var resp = await Client.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct);
                if (resp.StatusCode != HttpStatusCode.OK)
                {
                    errors.Add($"{uri.Host}: HTTP {(int)resp.StatusCode}");
                    continue;
                }
                await using var stream = await resp.Content.ReadAsStreamAsync(ct);
                using var ms = new MemoryStream();
                var buffer = new byte[8192];
                int read;
                while ((read = await stream.ReadAsync(buffer.AsMemory(), ct)) > 0)
                {
                    if (ms.Length + read > MaxBytes) throw new InvalidDataException("Каталог слишком большой.");
                    ms.Write(buffer, 0, read);
                }
                var catalog = JsonSerializer.Deserialize<TunnelCatalog>(ms.ToArray(),
                    new JsonSerializerOptions { PropertyNameCaseInsensitive = true })
                    ?? throw new InvalidDataException("Пустой каталог.");
                Validate(catalog);
                return catalog;
            }
            catch (OperationCanceledException) when (ct.IsCancellationRequested) { throw; }
            catch (Exception ex) { errors.Add(ex.Message); }
        }
        throw new InvalidOperationException("Не удалось получить каталог туннелей: " + string.Join(" | ", errors));
    }

    static void Validate(TunnelCatalog c)
    {
        if (!string.Equals(c.Mode, "roxy", StringComparison.Ordinal))
            throw new InvalidDataException($"Неподдерживаемый режим туннеля: {c.Mode}");
        if (!double.IsFinite(c.ClientToTunnelRttWeight) || c.ClientToTunnelRttWeight < 0 || c.ClientToTunnelRttWeight > 1000)
            throw new InvalidDataException("Некорректный вес клиентской задержки.");
        if (c.Pools.Count is < 1 or > 100) throw new InvalidDataException("Некорректное число групп туннелей.");
        int total = 0;
        foreach (var pool in c.Pools)
        {
            if (string.IsNullOrWhiteSpace(pool.Name) || pool.Name.Length > 128) throw new InvalidDataException("Некорректное имя группы.");
            foreach (var endpoint in pool.Tunnels)
            {
                if (string.IsNullOrWhiteSpace(endpoint.Name) || endpoint.Name.Length > 128) throw new InvalidDataException("Некорректное имя узла.");
                _ = TunnelProbe.ParseAddress(endpoint.Address);
                if (++total > 1000) throw new InvalidDataException("Слишком много узлов в каталоге.");
            }
        }
        if (total == 0) throw new InvalidDataException("Каталог не содержит узлов.");
    }
}

public static class TunnelProbe
{
    public const int ProbeCount = 5;
    public const int MinimumReplies = 3;
    public const int Concurrency = 8;
    static readonly TimeSpan Timeout = TimeSpan.FromSeconds(1);

    public static (string Host, int Port) ParseAddress(string address)
    {
        if (string.IsNullOrWhiteSpace(address) || address != address.Trim())
            throw new FormatException("Некорректный адрес туннеля.");
        string host, rawPort;
        if (address.StartsWith("[", StringComparison.Ordinal))
        {
            int close = address.IndexOf(']');
            if (close < 2 || close + 2 >= address.Length || address[close + 1] != ':')
                throw new FormatException("Некорректный IPv6-адрес.");
            host = address[1..close];
            rawPort = address[(close + 2)..];
        }
        else
        {
            int colon = address.LastIndexOf(':');
            if (colon <= 0) throw new FormatException("В адресе отсутствует порт.");
            host = address[..colon];
            rawPort = address[(colon + 1)..];
        }
        if (!int.TryParse(rawPort, out int port) || port is < 1 or >= 65535)
            throw new FormatException("Порт должен быть в диапазоне 1–65534.");
        if (host.Length > 253 || host.Any(char.IsWhiteSpace)) throw new FormatException("Некорректное имя узла.");
        return (host, port);
    }

    public static async Task<ProbeSample> ProbeAsync(TunnelEndpoint endpoint, CancellationToken outer)
    {
        var (host, port) = ParseAddress(endpoint.Address);
        using var cts = CancellationTokenSource.CreateLinkedTokenSource(outer);
        cts.CancelAfter(Timeout);
        try
        {
            var addresses = await Dns.GetHostAddressesAsync(host, cts.Token);
            foreach (var ip in addresses)
            {
                cts.Token.ThrowIfCancellationRequested();
                using var socket = new Socket(ip.AddressFamily, SocketType.Dgram, ProtocolType.Udp);
                try
                {
                    await socket.ConnectAsync(new IPEndPoint(ip, port + 1), cts.Token);
                    byte[] token = new byte[16];
                    RandomNumberGenerator.Fill(token);
                    byte[] response = new byte[65536];
                    var watch = Stopwatch.StartNew();
                    await socket.SendAsync(token.AsMemory(), SocketFlags.None, cts.Token);
                    while (true)
                    {
                        int n = await socket.ReceiveAsync(response.AsMemory(), SocketFlags.None, cts.Token);
                        if (n != 21 || !response.AsSpan(0, 16).SequenceEqual(token)) continue;
                        int serverMs = BinaryPrimitives.ReadInt32BigEndian(response.AsSpan(16, 4));
                        if (serverMs < 0) throw new InvalidDataException("Отрицательная задержка backend.");
                        return new ProbeSample(true, watch.Elapsed.TotalMilliseconds, serverMs, response[20] != 0);
                    }
                }
                catch (OperationCanceledException) when (outer.IsCancellationRequested) { throw; }
                catch (Exception) { }
            }
            return new ProbeSample(false, 0, 0, false);
        }
        catch (OperationCanceledException) when (outer.IsCancellationRequested) { throw; }
        catch { return new ProbeSample(false, 0, 0, false); }
    }

    public static ProbeMetrics Calculate(IReadOnlyList<ProbeSample> samples, string mode, double weight)
    {
        var good = samples.Where(x => x.Success).ToList();
        int successes = good.Count;
        double loss = samples.Count == 0 ? 1 : (double)(samples.Count - successes) / samples.Count;
        if (successes == 0) return new ProbeMetrics(samples.Count, 0, loss, 0, 0, 0, 0, 0, 0, double.PositiveInfinity);

        double client = good.Average(x => x.ClientMs);
        double server = good.Average(x => x.ServerMs);
        double[] totals = good.Select(x => x.ClientMs + x.ServerMs).ToArray();
        double[] ranking = mode switch
        {
            "client_rtt" => good.Select(x => x.ClientMs).ToArray(),
            "server_rtt" => good.Select(x => x.ServerMs).ToArray(),
            "game_weighted" => good.Select(x => x.ClientMs * weight + x.ServerMs).ToArray(),
            _ => totals
        };
        double median = Quantile(ranking, 0.5);
        double p90 = Quantile(ranking, 0.9);
        double[] chronological = good.Select(x => x.ClientMs + x.ServerMs).ToArray();
        double jitter = chronological.Length > 1
            ? Enumerable.Range(1, chronological.Length - 1).Average(i => Math.Abs(chronological[i] - chronological[i - 1]))
            : 0;
        double score = mode switch
        {
            "stability" => p90 + 1000 * loss,
            // Ультимативный режим балансирует суммарный RTT, хвостовую задержку,
            // джиттер и потери. Это сетевой показатель, не измерение hit registration.
            "ultimate" => median + 0.65 * (p90 - median) + 2.0 * jitter + 1500 * loss,
            _ => median + 0.5 * (p90 - median) + 1000 * loss
        };
        return new ProbeMetrics(samples.Count, successes, loss, client, server,
            Quantile(totals, 0.5), Quantile(totals, 0.9), totals.Max(), jitter, score);
    }

    static double Quantile(IEnumerable<double> values, double q)
    {
        var a = values.OrderBy(x => x).ToArray();
        if (a.Length == 0) return 0;
        if (q == 0.5 && a.Length % 2 == 0) return (a[a.Length / 2 - 1] + a[a.Length / 2]) / 2;
        int index = Math.Clamp((int)Math.Ceiling(a.Length * q) - 1, 0, a.Length - 1);
        return a[index];
    }
}

public sealed class TunnelSelection
{
    [JsonPropertyName("region")] public string Region { get; set; } = "";
    [JsonPropertyName("pool")] public string Pool { get; set; } = "";
    [JsonPropertyName("name")] public string Name { get; set; } = "";
    [JsonPropertyName("address")] public string Address { get; set; } = "";
}

public sealed class TunnelSearchSettings
{
    [JsonPropertyName("mode")] public string Mode { get; set; } = "ping";
    [JsonPropertyName("excluded_pools")] public Dictionary<string, List<string>> ExcludedPools { get; set; } = new();
    [JsonPropertyName("excluded_tunnels")] public Dictionary<string, List<string>> ExcludedTunnels { get; set; } = new();
}

public sealed class TunnelSettings
{
    [JsonPropertyName("version")] public int Version { get; set; } = 1;
    [JsonPropertyName("tunnel_overrides")] public Dictionary<string, TunnelSelection> TunnelOverrides { get; set; } = new();
    [JsonPropertyName("tunnel_search")] public TunnelSearchSettings TunnelSearch { get; set; } = new();
    [JsonPropertyName("auto_region")] public string AutoRegion { get; set; } = "";
}

public static class TunnelSettingsStore
{
    static readonly JsonSerializerOptions JsonOptions = new() { WriteIndented = true, PropertyNameCaseInsensitive = true };
    public static TunnelSettings Load()
    {
        try
        {
            var settings = JsonSerializer.Deserialize<TunnelSettings>(File.ReadAllText(AppPaths.SettingsFile), JsonOptions) ?? new();
            settings.TunnelOverrides ??= new();
            settings.TunnelSearch ??= new();
            settings.TunnelSearch.ExcludedPools ??= new();
            settings.TunnelSearch.ExcludedTunnels ??= new();
            if (string.IsNullOrWhiteSpace(settings.TunnelSearch.Mode)) settings.TunnelSearch.Mode = "ping";
            return settings;
        }
        catch { return new TunnelSettings(); }
    }

    public static void Save(TunnelSettings settings)
    {
        Directory.CreateDirectory(AppPaths.ConfigDirectory);
        string temp = AppPaths.SettingsFile + ".tmp";
        File.WriteAllText(temp, JsonSerializer.Serialize(settings, JsonOptions));
        if (File.Exists(AppPaths.SettingsFile)) File.Replace(temp, AppPaths.SettingsFile, null);
        else File.Move(temp, AppPaths.SettingsFile);
    }
}

public static class SwitcherIntegration
{
    const string Target = "start_protected_game.exe";
    const string KeyPath = @"SOFTWARE\Microsoft\Windows NT\CurrentVersion\Image File Execution Options\" + Target;
    static readonly string ExpectedService = Path.Combine(
        Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), "Stalzone Tunnel Switcher", "service.exe");

    public static bool IsInstalled()
    {
        try
        {
            using var baseKey = RegistryKey.OpenBaseKey(RegistryHive.LocalMachine, RegistryView.Registry64);
            using var key = baseKey.OpenSubKey(KeyPath);
            string? value = key?.GetValue("Debugger") as string;
            return string.Equals(value, "\"" + ExpectedService + "\"", StringComparison.OrdinalIgnoreCase);
        }
        catch { return false; }
    }

    public static async Task InstallOrUninstallAsync(bool install)
    {
        string cli = Path.Combine(AppContext.BaseDirectory, "cli.exe");
        string service = Path.Combine(AppContext.BaseDirectory, "service.exe");
        if (!File.Exists(cli) || (install && !File.Exists(service)))
            throw new FileNotFoundException("Рядом с программой должны находиться cli.exe и service.exe.");
        var psi = new ProcessStartInfo(cli, install ? "install" : "uninstall")
        {
            UseShellExecute = true,
            Verb = "runas",
            WorkingDirectory = AppContext.BaseDirectory
        };
        using var process = Process.Start(psi) ?? throw new InvalidOperationException("Не удалось запустить установщик.");
        await process.WaitForExitAsync();
        if (process.ExitCode != 0) throw new InvalidOperationException($"Установщик завершился с кодом {process.ExitCode}.");
    }
}
