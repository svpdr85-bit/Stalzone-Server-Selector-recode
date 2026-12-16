using System.Windows;
using System.Windows.Input;

namespace StalzoneServerSelector;

public partial class AboutWindow : Window
{
    const string AuthorNickname = "СидорАртефактов";

    public AboutWindow()
    {
        InitializeComponent();
    }

    void CopyNickname_Click(object sender, RoutedEventArgs e)
    {
        try
        {
            Clipboard.SetText(AuthorNickname);
            CopyStatus.Text = "Никнейм скопирован в буфер обмена.";
        }
        catch (Exception ex)
        {
            CopyStatus.Text = "Не удалось скопировать никнейм: " + ex.Message;
        }
    }

    void CloseButton_Click(object sender, RoutedEventArgs e) => Close();

    void TitleBar_MouseLeftButtonDown(object sender, MouseButtonEventArgs e)
    {
        if (e.ChangedButton == MouseButton.Left && e.ButtonState == MouseButtonState.Pressed)
            DragMove();
    }
}
