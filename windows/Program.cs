using System.Diagnostics;
using System.Net;
using System.Net.Http.Headers;
using System.Net.Http.Json;
using System.Runtime.InteropServices;
using System.Text.Json;

var json = new JsonSerializerOptions(JsonSerializerDefaults.Web) { WriteIndented = true };
if (args.Length == 3 && args[0] == "--pair")
{
    var origin = Origin(args[1]);
    var code = Console.ReadLine()?.Trim();
    if (string.IsNullOrEmpty(code)) throw new InvalidDataException("Falta el código de vinculación.");
    using var client = Client(origin);
    using var response = await client.PostAsJsonAsync("api/agent/pair", new { code });
    response.EnsureSuccessStatusCode();
    var pair = await response.Content.ReadFromJsonAsync<Pair>() ?? throw new InvalidDataException("Credencial vacía.");
    var path = Path.GetFullPath(args[2]);
    Directory.CreateDirectory(Path.GetDirectoryName(path)!);
    var previous = File.Exists(path) ? JsonSerializer.Deserialize<Settings>(File.ReadAllText(path), json) : null;
    var settings = (previous ?? new Settings("", "", false, [])) with { Url = origin.ToString(), AgentToken = pair.Token };
    File.WriteAllText(path, JsonSerializer.Serialize(settings, json));
    Console.WriteLine("Instancia de Pulso vinculada.");
    return;
}
if (args.Length != 1)
{
    Console.Error.WriteLine("Uso: Pulso.Agent <config.json> o --pair <origen HTTPS> <config.json> (código por entrada estándar)");
    Environment.ExitCode = 2;
    return;
}

var config = JsonSerializer.Deserialize<Settings>(File.ReadAllText(args[0]), json)
    ?? throw new InvalidDataException("Configuración vacía.");
using var instance = new Mutex(true, @"Local\Pulso.Agent", out var first);
if (!first) return;
using var http = Client(Origin(config.Url));
http.DefaultRequestHeaders.Authorization = new AuthenticationHeaderValue("Bearer", config.AgentToken);
using var stop = new CancellationTokenSource();
Console.CancelKeyPress += (_, e) => { e.Cancel = true; stop.Cancel(); };
var session = Guid.NewGuid().ToString("N");
string? networkError = null;
Console.WriteLine("Pulso listo.");
try
{
    while (!stop.IsCancellationRequested)
    {
        try
        {
            var game = Activity.Game(config.Games);
            using var heartbeat = await http.PostAsJsonAsync("api/agent/heartbeat",
                new { session, activity = game is null ? "" : $"Jugando a {game}" }, stop.Token);
            heartbeat.EnsureSuccessStatusCode();
            if (networkError is not null) Console.WriteLine("Conexión con Pulso recuperada.");
            networkError = null;
            var control = await heartbeat.Content.ReadFromJsonAsync<Control>(cancellationToken: stop.Token);
            var idle = Activity.Idle();
            if (control?.Order is { } order && (order.Mode == "immediate" ||
                game is null && idle >= order.DelayMs && !Handoff.Busy()))
            {
                using var claim = await http.PostAsJsonAsync("api/agent/claim",
                    new { session, order_id = order.Id, idle_ms = idle }, stop.Token);
                if (claim.StatusCode != HttpStatusCode.Conflict)
                {
                    claim.EnsureSuccessStatusCode();
                    if (!config.AllowShutdown) Console.WriteLine($"Simulación de apagado {order.Mode}.");
                    else
                    {
                        using var handoff = await Handoff.PrepareAsync(stop.Token);
                        if (order.Mode == "idle" && (Activity.Idle() < order.DelayMs || Activity.Game(config.Games) is not null))
                            Console.WriteLine("Apagado cancelado por actividad.");
                        else if (await Activity.ShutdownAsync(stop.Token))
                        {
                            Console.WriteLine($"Apagado {order.Mode} aceptado por Windows.");
                            await Task.Delay(TimeSpan.FromSeconds(10), stop.Token);
                            break;
                        }
                        else Console.Error.WriteLine("Windows rechazó el apagado.");
                    }
                }
            }
        }
        catch (Exception e) when (!stop.IsCancellationRequested && e is HttpRequestException or OperationCanceledException)
        {
            if (networkError != e.Message) Console.Error.WriteLine($"Error comunicando con Pulso: {e.Message}");
            networkError = e.Message;
        }
        await Task.Delay(750, stop.Token);
    }
}
catch (OperationCanceledException) when (stop.IsCancellationRequested) { }

static Uri Origin(string value)
{
    if (!Uri.TryCreate(value, UriKind.Absolute, out var url) || url.Scheme != Uri.UriSchemeHttps ||
        url.UserInfo.Length != 0 || url.AbsolutePath != "/" || url.Query.Length != 0 || url.Fragment.Length != 0)
        throw new InvalidDataException("Pulso requiere un origen HTTPS.");
    return url;
}
static HttpClient Client(Uri url) => new(new SocketsHttpHandler { AllowAutoRedirect = false })
    { BaseAddress = url, Timeout = TimeSpan.FromSeconds(3) };

sealed record Pair(string Token);
sealed record Order(string Id, string Mode, [property: System.Text.Json.Serialization.JsonPropertyName("delay_ms")] int DelayMs);
sealed record Control(Order? Order);
sealed record Settings(string Url, string AgentToken, bool AllowShutdown, string[] Games);

static class Activity
{
    [StructLayout(LayoutKind.Sequential)]
    private struct InputInfo { public uint Size; public uint Tick; }
    [DllImport("user32.dll")] [return: MarshalAs(UnmanagedType.Bool)]
    private static extern bool GetLastInputInfo(ref InputInfo info);
    [DllImport("kernel32.dll")]
    private static extern uint GetTickCount();

    public static long Idle()
    {
        var info = new InputInfo { Size = (uint)Marshal.SizeOf<InputInfo>() };
        return GetLastInputInfo(ref info) ? unchecked(GetTickCount() - info.Tick) : -1;
    }

    public static string? Game(string[]? games)
    {
        foreach (var game in games ?? [])
        {
            if (string.IsNullOrWhiteSpace(game)) continue;
            var name = Path.GetFileNameWithoutExtension(game);
            var processes = Process.GetProcessesByName(name);
            foreach (var process in processes) process.Dispose();
            if (processes.Length > 0) return name;
        }
        return null;
    }

    public static async Task<bool> ShutdownAsync(CancellationToken stop)
    {
        using var command = Process.Start(new ProcessStartInfo(
            Path.Combine(Environment.SystemDirectory, "shutdown.exe"), "/s /t 0")
            { UseShellExecute = false, CreateNoWindow = true });
        if (command is null) return false;
        await command.WaitForExitAsync(stop);
        return command.ExitCode == 0;
    }
}

sealed class Handoff(EventWaitHandle request) : IDisposable
{
    private const string Prefix = @"Local\HomeLlm.Worker.";
    private static EventWaitHandle? Open(string name)
    {
        try { return EventWaitHandle.TryOpenExisting(Prefix + name, out var handle) ? handle : null; }
        catch (UnauthorizedAccessException) { return null; }
    }

    public static bool Busy()
    {
        using var busy = Open("Busy");
        return busy?.WaitOne(0) == true;
    }

    public static async Task<Handoff?> PrepareAsync(CancellationToken stop)
    {
        var request = Open("PrepareShutdown");
        if (request is null) return null;
        using var ready = Open("ReadyForShutdown");
        var handoff = new Handoff(request);
        try
        {
            request.Set();
            if (ready is not null)
                for (var i = 0; i < 32 && !ready.WaitOne(0); i++) await Task.Delay(250, stop);
            return handoff;
        }
        catch { handoff.Dispose(); throw; }
    }

    public void Dispose()
    {
        request.Reset();
        request.Dispose();
    }
}
