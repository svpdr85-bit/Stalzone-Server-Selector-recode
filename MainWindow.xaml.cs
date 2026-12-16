using System.Collections.ObjectModel;
using System.Diagnostics;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Input;
using System.Windows.Threading;

namespace StalzoneServerSelector;

public partial class MainWindow : Window
{
    readonly ObservableCollection<TunnelRow> _rows = new();
    readonly Dictionary<TunnelRow, List<ProbeSample>> _samples = new();
    readonly TunnelSettings _settings = TunnelSettingsStore.Load();
    TunnelCatalog? _catalog;
    CancellationTokenSource? _probeCts;
    bool _loadingUi;
    bool _busy;
    readonly DispatcherTimer _clientStatusTimer = new() { Interval = TimeSpan.FromSeconds(2) };
    string _region = "ru";

    public MainWindow()
    {
        InitializeComponent();
        TunnelGrid.ItemsSource = _rows;
        var tunnelView = System.Windows.Data.CollectionViewSource.GetDefaultView(_rows);
        tunnelView.GroupDescriptions?.Add(new System.Windows.Data.PropertyGroupDescription(nameof(TunnelRow.Pool)));
        tunnelView.Filter = item => item is TunnelRow row &&
            (PoolFilter.SelectedItem is not ComboBoxItem selected || selected.Tag?.ToString() == "*" ||
             string.Equals(row.Pool, selected.Tag?.ToString(), StringComparison.OrdinalIgnoreCase));
        RegionBox.SelectedIndex = 0;
        ModeBox.SelectedIndex = ModeIndex(_settings.TunnelSearch.Mode);
        AutoCheck.IsChecked = string.Equals(_settings.AutoRegion, _region, StringComparison.OrdinalIgnoreCase);
        Loaded += async (_, _) =>
        {
            UpdateIntegrationStatus();
            UpdateClientStatus();
            _clientStatusTimer.Tick += (_, _) => UpdateClientStatus();
            _clientStatusTimer.Start();
            await LoadRegionAsync();
        };
        Closed += (_, _) =>
        {
            _probeCts?.Cancel();
            _clientStatusTimer.Stop();
        };
    }

    static int ModeIndex(string mode) => mode switch
    {
        "client_rtt" => 1,
        "server_rtt" => 2,
        "stability" => 3,
        "game_weighted" => 4,
        "ultimate" => 5,
        _ => 0
    };

    string CurrentMode => (ModeBox.SelectedItem as ComboBoxItem)?.Tag?.ToString() ?? "ping";
    double CurrentWeight => _catalog?.ClientToTunnelRttWeight ?? 1.0;

    string CurrentRegion()
    {
        if (RegionBox.SelectedItem is ComboBoxItem item && item.Tag is string tag) return tag;
        return "ru";
    }

    async void RegionBox_SelectionChanged(object sender, SelectionChangedEventArgs e)
    {
        if (!_loadingUi && IsLoaded)
        {
            _region = CurrentRegion();
            _loadingUi = true;
            AutoCheck.IsChecked = string.Equals(_settings.AutoRegion, _region, StringComparison.OrdinalIgnoreCase);
            _loadingUi = false;
            await LoadRegionAsync();
        }
    }

    void ModeBox_SelectionChanged(object sender, SelectionChangedEventArgs e)
    {
        if (_loadingUi || !IsLoaded) return;
        _settings.TunnelSearch.Mode = CurrentMode;
        TunnelSettingsStore.Save(_settings);
        RecalculateRows();
    }

    async Task LoadRegionAsync()
    {
        if (_busy) return;
        _region = CurrentRegion();
        SetBusy(true);
        _rows.Clear();
        _samples.Clear();
        _catalog = null;
        RegionInfo.Text = $"Загрузка каталога региона {_region.ToUpperInvariant()}…";
        StatusText.Text = "Обращение к каталогу STALZONE…";
        try
        {
            using var cts = new CancellationTokenSource(TimeSpan.FromSeconds(12));
            var catalog = await TunnelCatalogClient.FetchAsync(_region, cts.Token);
            _catalog = catalog;
            PoolFilter.Items.Clear();
            PoolFilter.Items.Add(new ComboBoxItem { Content = "Все группы", Tag = "*" });
            foreach (var pool in catalog.Pools)
            {
                PoolFilter.Items.Add(new ComboBoxItem { Content = pool.Name, Tag = pool.Name });
                foreach (var endpoint in pool.Tunnels)
                {
                    var row = new TunnelRow { Region = _region, Pool = pool.Name, Name = endpoint.Name, Address = endpoint.Address, IsBlocked = IsBlocked(pool.Name, endpoint.Name, endpoint.Address) };
                    _rows.Add(row);
                    _samples[row] = new List<ProbeSample>();
                }
            }
            PoolFilter.SelectedIndex = 0;
            System.Windows.Data.CollectionViewSource.GetDefaultView(_rows).Refresh();
            var selected = _settings.TunnelOverrides.TryGetValue(_region, out var saved) ? saved : null;
            bool savedSelectionWasBlocked = selected != null && IsBlocked(selected.Pool, selected.Name, selected.Address);
            if (savedSelectionWasBlocked)
            {
                _settings.TunnelOverrides.Remove(_region);
                if (string.Equals(_settings.AutoRegion, _region, StringComparison.OrdinalIgnoreCase)) _settings.AutoRegion = "";
                TunnelSettingsStore.Save(_settings);
                _loadingUi = true; AutoCheck.IsChecked = false; _loadingUi = false;
            }
            else if (selected != null) TunnelGrid.SelectedItem = _rows.FirstOrDefault(x => x.Address == selected.Address);
            RegionInfo.Text = $"{_region.ToUpperInvariant()}: {_rows.Count(x => !x.IsBlocked)} доступно · {_rows.Count(x => x.IsBlocked)} заблокировано · режим {catalog.Mode}";
            CatalogWeight.Text = $"Вес клиентского RTT: {catalog.ClientToTunnelRttWeight:0.###}";
            StatusText.Text = savedSelectionWasBlocked
                ? "Сохранённый сервер заблокирован, прежний выбор сброшен. Выберите другой сервер."
                : _rows.Count == 0 ? "В этом регионе нет доступных туннелей." : "Каталог загружен. Запусти проверку туннелей.";
            UpdateSelectionStatus();
        }
        catch (Exception ex)
        {
            RegionInfo.Text = "Не удалось загрузить каталог.";
            StatusText.Text = ex.Message;
        }
        finally { SetBusy(false); }
    }

    bool IsBlocked(string pool, string name, string address) =>
        (_settings.TunnelSearch.ExcludedPools.TryGetValue(_region, out var pools) && pools.Contains(pool, StringComparer.OrdinalIgnoreCase)) ||
        (_settings.TunnelSearch.ExcludedTunnels.TryGetValue(_region, out var tunnels) && tunnels.Contains(TunnelBlockKey(pool, name, address), StringComparer.OrdinalIgnoreCase));

    static string TunnelBlockKey(string pool, string name, string address) => $"{pool}|{name}|{address}";

    async void LoadButton_Click(object sender, RoutedEventArgs e) => await LoadRegionAsync();

    void BlocklistButton_Click(object sender, RoutedEventArgs e)
    {
        if (_catalog == null) { StatusText.Text = "Сначала загрузите каталог серверов."; return; }
        var dialog = new BlocklistWindow(_region, _catalog, _settings) { Owner = this };
        if (dialog.ShowDialog() == true)
        {
            foreach (var row in _rows) row.IsBlocked = IsBlocked(row.Pool, row.Name, row.Address);
            if (TunnelGrid.SelectedItem is TunnelRow selected && selected.IsBlocked) TunnelGrid.SelectedItem = null;
            var saved = _settings.TunnelOverrides.TryGetValue(_region, out var choice) ? choice : null;
            if (saved != null && IsBlocked(saved.Pool, saved.Name, saved.Address))
            {
                _settings.TunnelOverrides.Remove(_region);
                if (string.Equals(_settings.AutoRegion, _region, StringComparison.OrdinalIgnoreCase)) _settings.AutoRegion = "";
                TunnelSettingsStore.Save(_settings);
                _loadingUi = true; AutoCheck.IsChecked = false; _loadingUi = false;
                StatusText.Text = "Сохранённый сервер попал в блокировку. Выбор сброшен — выберите другой сервер.";
            }
            else StatusText.Text = "Список блокировок сохранён. Заблокированные серверы исключены из проверки и выбора.";
            System.Windows.Data.CollectionViewSource.GetDefaultView(_rows).Refresh();
            UpdateSelectionStatus();
        }
    }

    async void ProbeButton_Click(object sender, RoutedEventArgs e) => await ProbeAllAsync(false);
    async void UltimateButton_Click(object sender, RoutedEventArgs e)
    {
        if (ModeBox.SelectedIndex != 5) ModeBox.SelectedIndex = 5;
        _settings.TunnelSearch.Mode = "ultimate";
        try { TunnelSettingsStore.Save(_settings); } catch { }
        await ProbeAllAsync(true);
    }

    void PoolFilter_SelectionChanged(object sender, SelectionChangedEventArgs e)
    {
        if (!IsLoaded) return;
        System.Windows.Data.CollectionViewSource.GetDefaultView(_rows).Refresh();
        var visible = _rows.Where(IsPoolVisible).ToList();
        StatusText.Text = PoolFilter.SelectedItem is ComboBoxItem item && item.Tag?.ToString() != "*"
            ? $"Фильтр: группа {item.Content}. Показано серверов: {visible.Count}."
            : $"Показаны все группы. Серверов: {visible.Count}.";
    }

    bool IsPoolVisible(TunnelRow row) => PoolFilter.SelectedItem is not ComboBoxItem item ||
        item.Tag?.ToString() == "*" || string.Equals(row.Pool, item.Tag?.ToString(), StringComparison.OrdinalIgnoreCase);

    async Task ProbeAllAsync(bool autoSelect)
    {
        if (_busy || _rows.Count == 0 || _catalog == null) return;
        SetBusy(true);
        _probeCts?.Cancel();
        _probeCts = new CancellationTokenSource();
        var ct = _probeCts.Token;
        var rows = _rows.Where(IsPoolVisible).Where(x => !x.IsBlocked).ToList();
        if (rows.Count == 0) { SetBusy(false); StatusText.Text = "В выбранной группе нет доступных для проверки серверов (возможно, все заблокированы)."; return; }
        foreach (var row in rows) _samples[row] = new List<ProbeSample>();
        int done = 0;
        int total = rows.Count;
        StatusText.Text = $"Первичная проверка: 0/{total}";
        using var sem = new SemaphoreSlim(TunnelProbe.Concurrency);

        try
        {
            await Task.WhenAll(rows.Select(async row =>
            {
                await sem.WaitAsync(ct);
                try
                {
                    var sample = await TunnelProbe.ProbeAsync(new TunnelEndpoint { Name = row.Name, Address = row.Address }, ct);
                    lock (_samples[row]) _samples[row].Add(sample);
                }
                finally
                {
                    sem.Release();
                    int current = Interlocked.Increment(ref done);
                    Dispatcher.Invoke(() => StatusText.Text = $"Первичная проверка: {current}/{total}");
                }
            }));

            // Как в оригинальном Tunnel Switcher: после первичного прохода
            // каждый endpoint получает ещё четыре пробы, независимо от первого ответа.
            StatusText.Text = $"Серия измерений (ещё 4 пробы): 0/{total}";
            int retryDone = 0;
            await Task.WhenAll(rows.Select(async row =>
            {
                await sem.WaitAsync(ct);
                try
                {
                    for (int i = 1; i < TunnelProbe.ProbeCount; i++)
                    {
                        await Task.Delay(100, ct);
                        var sample = await TunnelProbe.ProbeAsync(new TunnelEndpoint { Name = row.Name, Address = row.Address }, ct);
                        lock (_samples[row]) _samples[row].Add(sample);
                    }
                }
                finally
                {
                    sem.Release();
                    int current = Interlocked.Increment(ref retryDone);
                    Dispatcher.Invoke(() => StatusText.Text = $"Серия измерений: {current}/{total}");
                }
            }));

            foreach (var row in rows)
            {
                List<ProbeSample> samples;
                lock (_samples[row]) samples = _samples[row].ToList();
                var metrics = TunnelProbe.Calculate(samples, CurrentMode, CurrentWeight);
                bool limited = samples.LastOrDefault(x => x.Success)?.LimitReached ?? false;
                row.SetMetrics(metrics, limited);
            }
            SortRows();
            var best = FindBest();
            StatusText.Text = best == null
                ? "Подходящий туннель не найден: недостаточно ответов или узлы недоступны."
                : $"Проверка завершена. Лучший: {best.Name} · итоговый пинг {best.TotalPingText} мс · оценка {best.ScoreText} · потери {best.LossText}.";
            if (autoSelect && best != null)
            {
                TunnelGrid.SelectedItem = best;
                TunnelGrid.ScrollIntoView(best);
                SaveSelection(best);
                StatusText.Text = $"Ультимативная проверка завершена. Выбран и сохранён {best.Name}: итоговый пинг {best.TotalPingText} мс.";
            }
        }
        catch (OperationCanceledException)
        {
            StatusText.Text = "Проверка отменена.";
        }
        catch (Exception ex)
        {
            StatusText.Text = "Ошибка проверки: " + ex.Message;
        }
        finally { SetBusy(false); }
    }

    void RecalculateRows()
    {
        foreach (var row in _rows)
        {
            if (!_samples.TryGetValue(row, out var samples) || samples.Count == 0) continue;
            var metrics = TunnelProbe.Calculate(samples, CurrentMode, CurrentWeight);
            bool limited = samples.LastOrDefault(x => x.Success)?.LimitReached ?? false;
            row.SetMetrics(metrics, limited);
        }
        SortRows();
    }

    TunnelRow? FindBest() => _rows
        .Where(x => IsPoolVisible(x) && !x.IsBlocked && x.Metrics is { Successes: >= TunnelProbe.MinimumReplies } && !x.LimitReached)
        .OrderBy(x => x.Metrics!.Score)
        .FirstOrDefault();

    void SortRows()
    {
        // Сначала разделяем площадки по группам, внутри каждой группы — лучший score выше.
        var ordered = _rows.OrderBy(x => x.Pool, StringComparer.OrdinalIgnoreCase)
            .ThenBy(x => x.Metrics?.Score ?? double.MaxValue)
            .ThenBy(x => x.Name, StringComparer.OrdinalIgnoreCase).ToList();
        _rows.Clear();
        foreach (var row in ordered) _rows.Add(row);
    }

    void BestButton_Click(object sender, RoutedEventArgs e)
    {
        var best = FindBest();
        if (best == null)
        {
            StatusText.Text = "Нет подходящего узла. Сначала проверь туннели; нужно минимум 3 ответа из 5.";
            return;
        }
        TunnelGrid.SelectedItem = best;
        TunnelGrid.ScrollIntoView(best);
        SaveSelection(best);
    }

    void SaveButton_Click(object sender, RoutedEventArgs e)
    {
        if (TunnelGrid.SelectedItem is not TunnelRow row || row.IsBlocked)
        {
            StatusText.Text = "Сначала выбери туннель в таблице.";
            return;
        }
        SaveSelection(row);
    }

    void SaveSelection(TunnelRow row)
    {
        if (row.IsBlocked) { StatusText.Text = "Нельзя сохранить заблокированный сервер."; return; }
        _settings.TunnelOverrides[_region] = new TunnelSelection
        {
            Region = _region, Pool = row.Pool, Name = row.Name, Address = row.Address
        };
        try
        {
            TunnelSettingsStore.Save(_settings);
            StatusText.Text = $"Сохранён туннель {row.Name} ({row.Address}) для региона {_region.ToUpperInvariant()}. Он будет передан игре при следующем запуске.";
            UpdateSelectionStatus();
        }
        catch (Exception ex) { StatusText.Text = "Не удалось сохранить настройки: " + ex.Message; }
    }

    void ClearButton_Click(object sender, RoutedEventArgs e)
    {
        _settings.TunnelOverrides.Remove(_region);
        if (string.Equals(_settings.AutoRegion, _region, StringComparison.OrdinalIgnoreCase))
        {
            _settings.AutoRegion = "";
            _loadingUi = true;
            AutoCheck.IsChecked = false;
            _loadingUi = false;
        }
        TunnelSettingsStore.Save(_settings);
        TunnelGrid.SelectedItem = null;
        StatusText.Text = $"Выбор для региона {_region.ToUpperInvariant()} сброшен.";
        UpdateSelectionStatus();
    }

    void AutoCheck_Changed(object sender, RoutedEventArgs e)
    {
        if (_loadingUi || !IsLoaded) return;
        _settings.AutoRegion = AutoCheck.IsChecked == true ? _region : "";
        try
        {
            TunnelSettingsStore.Save(_settings);
            StatusText.Text = AutoCheck.IsChecked == true
                ? $"При каждом запуске игры будет выполняться свежий поиск лучшего туннеля для {_region.ToUpperInvariant()}."
                : "Автоматический поиск при запуске выключен.";
            UpdateSelectionStatus();
        }
        catch (Exception ex) { StatusText.Text = "Не удалось сохранить настройки: " + ex.Message; }
    }

    void TunnelGrid_SelectionChanged(object sender, SelectionChangedEventArgs e) => UpdateSelectionStatus();

    void UpdateSelectionStatus()
    {
        bool hasManual = _settings.TunnelOverrides.ContainsKey(_region);
        bool auto = string.Equals(_settings.AutoRegion, _region, StringComparison.OrdinalIgnoreCase);
        if (auto) RegionInfo.Text = $"{_region.ToUpperInvariant()}: автоматический выбор при запуске включён";
        else if (hasManual) RegionInfo.Text = $"{_region.ToUpperInvariant()}: сохранён ручной выбор";
        else if (_catalog != null) RegionInfo.Text = $"{_region.ToUpperInvariant()}: {_rows.Count} туннелей";
    }

    void AboutButton_Click(object sender, RoutedEventArgs e)
    {
        var about = new AboutWindow { Owner = this };
        about.ShowDialog();
    }

    async void InstallButton_Click(object sender, RoutedEventArgs e)
    {
        if (_busy) return;
        SetBusy(true);
        try
        {
            StatusText.Text = "Запуск установки системной интеграции. Windows запросит права администратора.";
            await SwitcherIntegration.InstallOrUninstallAsync(true);
            UpdateIntegrationStatus();
            StatusText.Text = "Интеграция установлена. Выбор туннеля будет применяться при следующем запуске игры.";
        }
        catch (System.ComponentModel.Win32Exception ex) when (ex.NativeErrorCode == 1223)
        {
            StatusText.Text = "Установка отменена в запросе UAC.";
        }
        catch (Exception ex) { StatusText.Text = "Ошибка установки: " + ex.Message; }
        finally { SetBusy(false); }
    }

    async void RemoveButton_Click(object sender, RoutedEventArgs e)
    {
        if (_busy) return;
        var answer = MessageBox.Show("Удалить интеграцию запуска игры? Сохранённые настройки туннелей останутся.", "Подтверждение",
            MessageBoxButton.YesNo, MessageBoxImage.Question);
        if (answer != MessageBoxResult.Yes) return;
        SetBusy(true);
        try
        {
            StatusText.Text = "Удаление системной интеграции…";
            await SwitcherIntegration.InstallOrUninstallAsync(false);
            UpdateIntegrationStatus();
            StatusText.Text = "Интеграция удалена. Сохранённые настройки не удалены.";
        }
        catch (System.ComponentModel.Win32Exception ex) when (ex.NativeErrorCode == 1223)
        {
            StatusText.Text = "Удаление отменено в запросе UAC.";
        }
        catch (Exception ex) { StatusText.Text = "Ошибка удаления: " + ex.Message; }
        finally { SetBusy(false); }
    }

    void TitleBar_MouseLeftButtonDown(object sender, MouseButtonEventArgs e)
    {
        if (e.ChangedButton == MouseButton.Left)
        {
            if (e.ClickCount == 2) ToggleWindowState();
            else DragMove();
        }
    }

    void MinimizeButton_Click(object sender, RoutedEventArgs e) => WindowState = WindowState.Minimized;
    void MaximizeButton_Click(object sender, RoutedEventArgs e) => ToggleWindowState();
    void CloseButton_Click(object sender, RoutedEventArgs e) => Close();

    void ToggleWindowState() => WindowState = WindowState == WindowState.Maximized
        ? WindowState.Normal : WindowState.Maximized;

    void UpdateClientStatus()
    {
        var gameProcesses = Process.GetProcessesByName("start_protected_game");
        bool running = gameProcesses.Length > 0;
        foreach (var process in gameProcesses) process.Dispose();
        ClientStatus.Text = running ? "ИГРА ЗАПУЩЕНА · процесс обнаружен" : "ИГРА НЕ ЗАПУЩЕНА";
        ClientRuntimeStatus.Text = running
            ? "Клиент обнаружен. Интеграция применяется при запуске защищённой игры."
            : "Мониторинг активен · ожидается запуск игрового клиента.";
        var statusColor = running
            ? System.Windows.Media.Color.FromRgb(92, 220, 145)
            : System.Windows.Media.Color.FromRgb(135, 148, 170);
        ClientStatus.Foreground = new System.Windows.Media.SolidColorBrush(statusColor);
        ClientStatusDot.Fill = new System.Windows.Media.SolidColorBrush(statusColor);
    }

    void UpdateIntegrationStatus()
    {
        bool installed = SwitcherIntegration.IsInstalled();
        IntegrationStatus.Text = installed ? "Интеграция установлена" : "Интеграция не установлена";
        IntegrationStatus.Foreground = new System.Windows.Media.SolidColorBrush(
            installed ? System.Windows.Media.Color.FromRgb(92, 220, 145) : System.Windows.Media.Color.FromRgb(242, 198, 109));
    }

    void SetBusy(bool busy)
    {
        _busy = busy;
        LoadButton.IsEnabled = !busy;
        ProbeButton.IsEnabled = !busy;
        BestButton.IsEnabled = !busy;
        UltimateButton.IsEnabled = !busy;
        SaveButton.IsEnabled = !busy;
        ClearButton.IsEnabled = !busy;
        InstallButton.IsEnabled = !busy;
        RemoveButton.IsEnabled = !busy;
        RegionBox.IsEnabled = !busy;
        ModeBox.IsEnabled = !busy;
        PoolFilter.IsEnabled = !busy;
        BlocklistButton.IsEnabled = !busy;
        TunnelGrid.IsEnabled = !busy;
    }
}
