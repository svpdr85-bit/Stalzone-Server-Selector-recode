using System.Collections.ObjectModel;
using System.ComponentModel;
using System.Runtime.CompilerServices;
using System.Windows;

namespace StalzoneServerSelector;

public sealed class BlockEntry : INotifyPropertyChanged
{
    bool _blocked;
    public string Key { get; init; } = "";
    public string Label { get; init; } = "";
    public bool Blocked { get => _blocked; set { if (_blocked == value) return; _blocked = value; PropertyChanged?.Invoke(this, new PropertyChangedEventArgs(nameof(Blocked))); } }
    public event PropertyChangedEventHandler? PropertyChanged;
}

public partial class BlocklistWindow : Window
{
    readonly string _region;
    readonly TunnelSettings _rootSettings;
    readonly TunnelSearchSettings _settings;
    readonly ObservableCollection<BlockEntry> _groups = new();
    readonly ObservableCollection<BlockEntry> _tunnels = new();

    public BlocklistWindow(string region, TunnelCatalog catalog, TunnelSettings rootSettings)
    {
        InitializeComponent();
        _region = region;
        _rootSettings = rootSettings;
        _settings = rootSettings.TunnelSearch;
        var blockedGroups = _settings.ExcludedPools.TryGetValue(region, out var g) ? g : new List<string>();
        var blockedTunnels = _settings.ExcludedTunnels.TryGetValue(region, out var t) ? t : new List<string>();
        foreach (var pool in catalog.Pools.OrderBy(x => x.Name, StringComparer.OrdinalIgnoreCase))
            _groups.Add(new BlockEntry { Key = pool.Name, Label = pool.Name, Blocked = blockedGroups.Contains(pool.Name, StringComparer.OrdinalIgnoreCase) });
        foreach (var entry in catalog.Pools.SelectMany(pool => pool.Tunnels.Select(tunnel => new { pool.Name, Tunnel = tunnel }))
                     .OrderBy(x => x.Name, StringComparer.OrdinalIgnoreCase).ThenBy(x => x.Tunnel.Name, StringComparer.OrdinalIgnoreCase))
            _tunnels.Add(new BlockEntry { Key = $"{entry.Name}|{entry.Tunnel.Name}|{entry.Tunnel.Address}", Label = $"{entry.Name}  ·  {entry.Tunnel.Name}  ·  {entry.Tunnel.Address}",
                Blocked = blockedTunnels.Contains(entry.Tunnel.Address, StringComparer.OrdinalIgnoreCase) });
        GroupsList.ItemsSource = _groups;
        TunnelsList.ItemsSource = _tunnels;
        UpdateCount();
        foreach (var item in _groups) item.PropertyChanged += (_, _) => UpdateCount();
        foreach (var item in _tunnels) item.PropertyChanged += (_, _) => UpdateCount();
    }

    void UpdateCount() => CountText.Text = $"Заблокировано групп: {_groups.Count(x => x.Blocked)} · отдельных узлов: {_tunnels.Count(x => x.Blocked)}";
    void Cancel_Click(object sender, RoutedEventArgs e) => DialogResult = false;

    void Apply_Click(object sender, RoutedEventArgs e)
    {
        _settings.ExcludedPools[_region] = _groups.Where(x => x.Blocked).Select(x => x.Key).ToList();
        _settings.ExcludedTunnels[_region] = _tunnels.Where(x => x.Blocked).Select(x => x.Key).Distinct(StringComparer.OrdinalIgnoreCase).ToList();
        TunnelSettingsStore.Save(_rootSettings);
        DialogResult = true;
    }
}
